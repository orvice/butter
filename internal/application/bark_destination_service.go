package application

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"butterfly.orx.me/core/log"
	"connectrpc.com/connect"
	"github.com/google/uuid"

	"go.orx.me/apps/butter/internal/barksend"
	"go.orx.me/apps/butter/internal/notify"
	barkrepo "go.orx.me/apps/butter/internal/repo/bark"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
	"go.orx.me/apps/butter/internal/secretbox"
	"go.orx.me/apps/butter/internal/transport/connectx"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// barkTestMessageText is sent when SendBarkTestMessage gets no text.
const barkTestMessageText = "Butter test message. If you can read this, the Bark destination is reachable."

// BarkSender is the outbound seam the test-message RPC uses: the same
// notify.BarkDelivery every Notify Group and Automation delivery goes through.
type BarkSender = notify.BarkDelivery

// BarkDestinationServiceServer implements agentsv1connect.BarkDestinationServiceHandler
// (KON-275). A Destination is a workspace-scoped Bark endpoint: server URL,
// default push parameters and an encrypted, write-only device key. Notify Groups
// reference it by ID.
type BarkDestinationServiceServer struct {
	repo    barkrepo.Repository
	keyring *secretbox.Keyring
	sender  BarkSender
	// notifyGroups backs the delete reference guard: a Destination a Notify
	// Group still points at cannot be removed.
	notifyGroups configrepo.NotifyGroupRepository
}

func NewBarkDestinationServiceServer(repo barkrepo.Repository) *BarkDestinationServiceServer {
	return &BarkDestinationServiceServer{repo: repo}
}

// SetRepo wires the repository after bootstrap.
func (s *BarkDestinationServiceServer) SetRepo(repo barkrepo.Repository) { s.repo = repo }

// SetKeyring wires credential encryption after bootstrap. Without it, device
// key writes are refused (a nil keyring fails closed).
func (s *BarkDestinationServiceServer) SetKeyring(k *secretbox.Keyring) { s.keyring = k }

// SetSender wires the unified Bark sender used by SendBarkTestMessage.
func (s *BarkDestinationServiceServer) SetSender(sender BarkSender) { s.sender = sender }

// SetNotifyGroupRepo wires the Notify Group repository used by the delete
// reference guard.
func (s *BarkDestinationServiceServer) SetNotifyGroupRepo(repo configrepo.NotifyGroupRepository) {
	s.notifyGroups = repo
}

func (s *BarkDestinationServiceServer) requireRepo() error {
	if s.repo == nil {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("bark destination repository not configured"))
	}
	return nil
}

func (s *BarkDestinationServiceServer) requireKeyring() error {
	if s.keyring == nil {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("credential encryption is not configured"))
	}
	return nil
}

func mapBarkRepoErr(err error) *connect.Error {
	switch {
	case errors.Is(err, barkrepo.ErrNotFound):
		return connectx.NotFound(err.Error())
	case errors.Is(err, barkrepo.ErrKeyExists):
		return connect.NewError(connect.CodeAlreadyExists, err)
	default:
		return connectx.InternalWith(err)
	}
}

// mapBarkSendErr translates a send failure. Everything the sender returns is
// already scrubbed of the device key.
func mapBarkSendErr(err error) *connect.Error {
	switch {
	case errors.Is(err, barksend.ErrDestinationNotFound):
		return connectx.NotFound(err.Error())
	default:
		return connect.NewError(connect.CodeFailedPrecondition, err)
	}
}

// encryptDeviceKey seals a write-only device key.
func (s *BarkDestinationServiceServer) encryptDeviceKey(ctx context.Context, field, deviceKey string) (barkrepo.Credential, error) {
	deviceKey = strings.TrimSpace(deviceKey)
	if deviceKey == "" {
		return barkrepo.Credential{}, connectx.RequiredArgument(field)
	}
	if err := s.requireKeyring(); err != nil {
		return barkrepo.Credential{}, err
	}
	ciphertext, keyID, err := s.keyring.Encrypt(ctx, []byte(deviceKey))
	if err != nil {
		// The wrapped error comes from the keyring, never from the plaintext.
		return barkrepo.Credential{}, connectx.InternalWith(fmt.Errorf("encrypt bark device key: %w", err))
	}
	return barkrepo.Credential{Ciphertext: ciphertext, KeyID: keyID}, nil
}

// --- Validation -------------------------------------------------------------

func isHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}

// validateBarkPushFields checks the optional push parameters shared by a
// Destination's defaults and a Notify Group target's overrides, so a bad value
// fails while the operator is editing instead of at delivery time.
func validateBarkPushFields(prefix, level, icon, tapURL string) error {
	switch strings.TrimSpace(level) {
	case "", "active", "timeSensitive", "passive", "critical":
	default:
		return connectx.InvalidArgument(prefix+"level",
			"must be one of active, timeSensitive, passive, critical")
	}
	if v := strings.TrimSpace(icon); v != "" && !isHTTPURL(v) {
		return connectx.InvalidArgument(prefix+"icon", "must be an http or https URL with a host")
	}
	if v := strings.TrimSpace(tapURL); v != "" {
		u, err := url.Parse(v)
		if err != nil || u.Scheme == "" {
			return connectx.InvalidArgument(prefix+"url", "must be a URL with a scheme")
		}
	}
	return nil
}

// normalizeBarkDestination validates the operator-supplied mutable fields and
// returns a fresh message carrying only them, so caller-supplied server-owned
// fields can never bypass normalization. `id` and `key` are left for the caller.
func normalizeBarkDestination(in *agentsv1.BarkDestination) (*agentsv1.BarkDestination, error) {
	serverURL := strings.TrimRight(strings.TrimSpace(in.GetServerUrl()), "/")
	if serverURL != "" && !isHTTPURL(serverURL) {
		return nil, connectx.InvalidArgument("destination.server_url", "must be an http or https URL with a host")
	}
	if err := validateBarkPushFields("destination.", in.GetLevel(), in.GetIcon(), in.GetUrl()); err != nil {
		return nil, err
	}
	var metadata map[string]string
	if len(in.GetMetadata()) > 0 {
		metadata = make(map[string]string, len(in.GetMetadata()))
		for k, v := range in.GetMetadata() {
			metadata[k] = v
		}
	}
	return &agentsv1.BarkDestination{
		Name:            strings.TrimSpace(in.GetName()),
		ServerUrl:       serverURL,
		OutboundEnabled: in.GetOutboundEnabled(),
		Group:           strings.TrimSpace(in.GetGroup()),
		Level:           strings.TrimSpace(in.GetLevel()),
		Sound:           strings.TrimSpace(in.GetSound()),
		Icon:            strings.TrimSpace(in.GetIcon()),
		Url:             strings.TrimSpace(in.GetUrl()),
		Metadata:        metadata,
	}, nil
}

// --- RPCs -------------------------------------------------------------------

func (s *BarkDestinationServiceServer) ListBarkDestinations(ctx context.Context, _ *connect.Request[agentsv1.ListBarkDestinationsRequest]) (*connect.Response[agentsv1.ListBarkDestinationsResponse], error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	workspaceID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	dests, err := s.repo.List(ctx, workspaceID)
	if err != nil {
		return nil, mapBarkRepoErr(err)
	}
	return connect.NewResponse(&agentsv1.ListBarkDestinationsResponse{Destinations: dests}), nil
}

func (s *BarkDestinationServiceServer) GetBarkDestination(ctx context.Context, req *connect.Request[agentsv1.GetBarkDestinationRequest]) (*connect.Response[agentsv1.GetBarkDestinationResponse], error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	workspaceID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	dest, err := s.repo.Get(ctx, workspaceID, strings.TrimSpace(req.Msg.GetId()))
	if err != nil {
		return nil, mapBarkRepoErr(err)
	}
	return connect.NewResponse(&agentsv1.GetBarkDestinationResponse{Destination: dest}), nil
}

func (s *BarkDestinationServiceServer) CreateBarkDestination(ctx context.Context, req *connect.Request[agentsv1.CreateBarkDestinationRequest]) (*connect.Response[agentsv1.CreateBarkDestinationResponse], error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	workspaceID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	input := req.Msg.GetDestination()
	if input == nil {
		return nil, connectx.RequiredArgument("destination")
	}
	key := strings.TrimSpace(input.GetKey())
	if key == "" {
		return nil, connectx.RequiredArgument("destination.key")
	}
	dest, err := normalizeBarkDestination(input)
	if err != nil {
		return nil, err
	}
	dest.Id = uuid.NewString()
	dest.Key = key
	if dest.Name == "" {
		dest.Name = key
	}
	cred, err := s.encryptDeviceKey(ctx, "device_key", req.Msg.GetDeviceKey())
	if err != nil {
		return nil, err
	}
	created, err := s.repo.Create(ctx, workspaceID, dest, cred)
	if err != nil {
		return nil, mapBarkRepoErr(err)
	}
	log.FromContext(ctx).Info("bark destination created",
		"id", created.GetId(), "key", created.GetKey(), "workspace_id", workspaceID)
	return connect.NewResponse(&agentsv1.CreateBarkDestinationResponse{Destination: created}), nil
}

func (s *BarkDestinationServiceServer) UpdateBarkDestination(ctx context.Context, req *connect.Request[agentsv1.UpdateBarkDestinationRequest]) (*connect.Response[agentsv1.UpdateBarkDestinationResponse], error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	workspaceID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	input := req.Msg.GetDestination()
	id := strings.TrimSpace(input.GetId())
	if id == "" {
		return nil, connectx.RequiredArgument("destination.id")
	}
	// `key` is immutable: a differing value is refused rather than ignored so a
	// rename attempt is visible to the caller.
	current, err := s.repo.Get(ctx, workspaceID, id)
	if err != nil {
		return nil, mapBarkRepoErr(err)
	}
	if key := strings.TrimSpace(input.GetKey()); key != "" && key != current.GetKey() {
		return nil, connectx.InvalidArgument("destination.key", "is immutable")
	}
	next, err := normalizeBarkDestination(input)
	if err != nil {
		return nil, err
	}
	next.Id = current.GetId()
	next.Key = current.GetKey()
	if next.Name == "" {
		next.Name = current.GetKey()
	}
	updated, err := s.repo.Update(ctx, workspaceID, next)
	if err != nil {
		return nil, mapBarkRepoErr(err)
	}
	log.FromContext(ctx).Info("bark destination updated",
		"id", updated.GetId(), "key", updated.GetKey(), "workspace_id", workspaceID)
	return connect.NewResponse(&agentsv1.UpdateBarkDestinationResponse{Destination: updated}), nil
}

func (s *BarkDestinationServiceServer) DeleteBarkDestination(ctx context.Context, req *connect.Request[agentsv1.DeleteBarkDestinationRequest]) (*connect.Response[agentsv1.DeleteBarkDestinationResponse], error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	workspaceID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	id := strings.TrimSpace(req.Msg.GetId())
	dest, err := s.repo.Get(ctx, workspaceID, id)
	if err != nil {
		return nil, mapBarkRepoErr(err)
	}
	// A Notify Group whose Destination vanished is an alert that silently goes
	// nowhere; refuse the delete and name the groups instead (same contract as
	// the Telegram and ButterBox reference guards).
	if err := s.checkRemovable(ctx, workspaceID, dest); err != nil {
		return nil, err
	}
	if err := s.repo.Delete(ctx, workspaceID, id); err != nil {
		return nil, mapBarkRepoErr(err)
	}
	log.FromContext(ctx).Info("bark destination deleted",
		"id", id, "key", dest.GetKey(), "workspace_id", workspaceID)
	return connect.NewResponse(&agentsv1.DeleteBarkDestinationResponse{}), nil
}

// checkRemovable returns a FailedPrecondition error naming every Notify Group
// in the workspace that still has a Bark target bound to the Destination.
func (s *BarkDestinationServiceServer) checkRemovable(ctx context.Context, workspaceID string, dest *agentsv1.BarkDestination) error {
	if s.notifyGroups == nil {
		return nil
	}
	groups, err := s.notifyGroups.ListNotifyGroups(ctx, workspaceID)
	if err != nil {
		return connectx.InternalWith(err)
	}
	var refs []string
	for _, group := range groups {
		for _, target := range group.GetTargets() {
			if target.GetType() == agentsv1.NotifyTargetType_NOTIFY_TARGET_TYPE_BARK &&
				strings.TrimSpace(target.GetBark().GetDestinationId()) == dest.GetId() {
				refs = append(refs, group.GetName())
				break
			}
		}
	}
	if len(refs) == 0 {
		return nil
	}
	sort.Strings(refs)
	return connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf(
		"bark destination %q is referenced by notify groups: %s; unbind or delete them first",
		dest.GetKey(), strings.Join(refs, ", ")))
}

func (s *BarkDestinationServiceServer) RotateBarkDestinationCredential(ctx context.Context, req *connect.Request[agentsv1.RotateBarkDestinationCredentialRequest]) (*connect.Response[agentsv1.RotateBarkDestinationCredentialResponse], error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	workspaceID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	id := strings.TrimSpace(req.Msg.GetId())
	if _, err := s.repo.Get(ctx, workspaceID, id); err != nil {
		return nil, mapBarkRepoErr(err)
	}
	cred, err := s.encryptDeviceKey(ctx, "device_key", req.Msg.GetDeviceKey())
	if err != nil {
		return nil, err
	}
	updated, err := s.repo.SetCredential(ctx, workspaceID, id, cred)
	if err != nil {
		return nil, mapBarkRepoErr(err)
	}
	log.FromContext(ctx).Info("bark destination credential rotated",
		"id", id, "key", updated.GetKey(), "workspace_id", workspaceID)
	return connect.NewResponse(&agentsv1.RotateBarkDestinationCredentialResponse{Destination: updated}), nil
}

func (s *BarkDestinationServiceServer) SendBarkTestMessage(ctx context.Context, req *connect.Request[agentsv1.SendBarkTestMessageRequest]) (*connect.Response[agentsv1.SendBarkTestMessageResponse], error) {
	if err := s.requireRepo(); err != nil {
		return nil, err
	}
	if s.sender == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("bark sender is not configured"))
	}
	workspaceID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	id := strings.TrimSpace(req.Msg.GetId())
	text := strings.TrimSpace(req.Msg.GetText())
	if text == "" {
		text = barkTestMessageText
	}
	// The explicit test goes through the same path as real deliveries, so a
	// disabled Destination or a missing key fails here exactly as it would
	// for an alert.
	if err := s.sender.SendToDestination(ctx, workspaceID, id, notify.Message{Title: "Butter", Text: text}, notify.BarkOverrides{}); err != nil {
		return nil, mapBarkSendErr(err)
	}
	dest, err := s.repo.Get(ctx, workspaceID, id)
	if err != nil {
		return nil, mapBarkRepoErr(err)
	}
	log.FromContext(ctx).Info("bark test message sent",
		"id", id, "key", dest.GetKey(), "workspace_id", workspaceID)
	return connect.NewResponse(&agentsv1.SendBarkTestMessageResponse{Destination: dest}), nil
}
