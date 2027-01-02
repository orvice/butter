package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/pressly/goose/v3"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// gitContentMigration ends the time when a workspace could keep its agents' texts
// in a Git repository (ADR-0026): the agents get the texts that were in effect, and
// the tables go. It is not an SQL file because it has to change what is in specs,
// which PostgreSQL cannot read if there is a \u0000 in them, and it is one
// transaction so that no Pod of an earlier version publishes anything in between.
var gitContentMigration = goose.NewGoMigration(20270102081500, &goose.GoFunc{RunTx: dropGitContent}, nil)

func dropGitContent(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `LOCK TABLE workspace_repo_bindings, agent_content_snapshots, agent_operations IN ACCESS EXCLUSIVE MODE`); err != nil {
		return err
	}
	// The operations first: what they were to write may have been published since,
	// and a changed spec no longer has the status of a creation that was cut short.
	if err := endGitOperations(ctx, tx); err != nil {
		return err
	}
	if err := storePublishedTexts(ctx, tx); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DROP TABLE workspace_repo_bindings, agent_content_snapshots, repo_cache_files, repo_cache_snapshots`)
	return err
}

// storePublishedTexts gives the agents of each bound workspace the texts of its
// active commit, which until now only replaced theirs when they were read.
func storePublishedTexts(ctx context.Context, tx *sql.Tx) error {
	bindings, err := readRows(ctx, tx, `SELECT workspace_id, '', spec FROM workspace_repo_bindings`)
	if err != nil {
		return err
	}
	for _, b := range bindings {
		var binding struct {
			ActiveCommitSha string `json:"activeCommitSha"`
		}
		if err := json.Unmarshal(b.spec, &binding); err != nil {
			return fmt.Errorf("repository binding of workspace %s: %w", b.workspaceID, err)
		}
		if binding.ActiveCommitSha == "" {
			continue // nothing was published, so the agents have their own texts
		}
		var entries []byte
		err := tx.QueryRowContext(ctx, `SELECT entries FROM agent_content_snapshots WHERE workspace_id = $1 AND commit_sha = $2`,
			b.workspaceID, binding.ActiveCommitSha).Scan(&entries)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("workspace %s takes the texts of its agents from commit %s of its Git repository, but they are not stored: start the previous version of Butter, sync or remove the repository binding there, and upgrade again", b.workspaceID, binding.ActiveCommitSha)
		}
		if err != nil {
			return err
		}
		var texts map[string]struct {
			Description       string `json:"description"`
			Instruction       string `json:"instruction"`
			GlobalInstruction string `json:"global_instruction"`
		}
		if err := json.Unmarshal(entries, &texts); err != nil {
			return fmt.Errorf("agent content of workspace %s: %w", b.workspaceID, err)
		}
		for agentID, text := range texts {
			if err := changeAgent(ctx, tx, b.workspaceID, agentID, func(agent *agentsv1.Agent) {
				setTexts(agent, text.Description, text.Instruction, text.GlobalInstruction)
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// endGitOperations removes the operations that wrote to Git. An agent whose
// creation did not get that far gets the texts it was to have, and becomes active:
// nothing else could complete it any more.
func endGitOperations(ctx context.Context, tx *sql.Tx) error {
	operations, err := readRows(ctx, tx, `SELECT workspace_id, operation_id, spec FROM agent_operations`)
	if err != nil {
		return err
	}
	for _, o := range operations {
		var op struct {
			Type        string `json:"type"`
			AgentID     string `json:"agentId"`
			RequestJSON string `json:"requestJson"`
		}
		if err := json.Unmarshal(o.spec, &op); err != nil {
			return fmt.Errorf("agent operation %s: %w", o.id, err)
		}
		switch op.Type {
		case "AGENT_OPERATION_TYPE_CREATE":
			if err := completeCreation(ctx, tx, o.workspaceID, op.AgentID, op.RequestJSON); err != nil {
				return err
			}
		case "AGENT_OPERATION_TYPE_UPDATE_CONFIGURATION":
		default:
			if err := dropGitSteps(ctx, tx, o); err != nil {
				return err
			}
			continue
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM agent_operations WHERE workspace_id = $1 AND operation_id = $2`, o.workspaceID, o.id); err != nil {
			return err
		}
	}
	return nil
}

func completeCreation(ctx context.Context, tx *sql.Tx, workspaceID, agentID, requestJSON string) error {
	var spec []byte
	err := tx.QueryRowContext(ctx, `SELECT spec FROM agents WHERE workspace_id = $1 AND agent_id = $2`, workspaceID, agentID).Scan(&spec)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var agent struct {
		LifecycleStatus string `json:"lifecycleStatus"`
	}
	if err := json.Unmarshal(spec, &agent); err != nil {
		return fmt.Errorf("agent %s of workspace %s: %w", agentID, workspaceID, err)
	}
	if agent.LifecycleStatus != "AGENT_LIFECYCLE_STATUS_PROVISIONING" && agent.LifecycleStatus != "AGENT_LIFECYCLE_STATUS_ERROR" {
		return nil
	}
	var request struct {
		InitialContent struct {
			Description  string `json:"description"`
			Prompt       string `json:"prompt"`
			GlobalPrompt string `json:"globalPrompt"`
		} `json:"initialContent"`
	}
	if err := json.Unmarshal([]byte(requestJSON), &request); err != nil {
		return fmt.Errorf("request to create agent %s of workspace %s: %w", agentID, workspaceID, err)
	}
	return changeAgent(ctx, tx, workspaceID, agentID, func(agent *agentsv1.Agent) {
		text := request.InitialContent
		setTexts(agent, text.Description, text.Prompt, text.GlobalPrompt)
		agent.LifecycleStatus = agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_ACTIVE
	})
}

// dropGitSteps takes the steps that are no longer known out of an operation.
func dropGitSteps(ctx context.Context, tx *sql.Tx, o specRow) error {
	op := &agentsv1.AgentOperation{}
	if err := DecodeSpec(o.spec, op); err != nil {
		return fmt.Errorf("agent operation %s: %w", o.id, err)
	}
	steps := len(op.Steps)
	op.Steps = slices.DeleteFunc(op.Steps, func(s *agentsv1.AgentOperationStep) bool {
		return s.GetKind() == agentsv1.AgentOperationStepKind_AGENT_OPERATION_STEP_KIND_UNSPECIFIED
	})
	if len(op.Steps) == steps {
		return nil
	}
	spec, err := EncodeSpec(op)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE agent_operations SET spec = $3 WHERE workspace_id = $1 AND operation_id = $2`, o.workspaceID, o.id, string(spec))
	return err
}

func setTexts(agent *agentsv1.Agent, description, instruction, globalInstruction string) {
	agent.Description = description
	if agent.Config == nil {
		agent.Config = &agentsv1.AgentConfig{}
	}
	agent.Config.Instruction, agent.Config.GlobalInstruction = instruction, globalInstruction
}

// changeAgent changes the spec of an agent, if there is one.
func changeAgent(ctx context.Context, tx *sql.Tx, workspaceID, agentID string, change func(*agentsv1.Agent)) error {
	var spec []byte
	err := tx.QueryRowContext(ctx, `SELECT spec FROM agents WHERE workspace_id = $1 AND agent_id = $2 FOR UPDATE`, workspaceID, agentID).Scan(&spec)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	agent := &agentsv1.Agent{}
	if err := DecodeSpec(spec, agent); err != nil {
		return fmt.Errorf("agent %s of workspace %s: %w", agentID, workspaceID, err)
	}
	change(agent)
	changed, err := EncodeSpec(agent)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE agents SET spec = $3 WHERE workspace_id = $1 AND agent_id = $2`, workspaceID, agentID, string(changed))
	return err
}

type specRow struct {
	workspaceID, id string
	spec            []byte
}

// readRows reads all rows first, since a transaction has one connection.
func readRows(ctx context.Context, tx *sql.Tx, query string) ([]specRow, error) {
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []specRow
	for rows.Next() {
		var r specRow
		if err := rows.Scan(&r.workspaceID, &r.id, &r.spec); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
