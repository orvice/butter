//
//  Generated code. Do not modify.
//  source: agents/v1/bark.proto
//

import "package:connectrpc/connect.dart" as connect;
import "bark.pb.dart" as agentsv1bark;

/// BarkDestinationService manages the workspace's Bark Destinations.
abstract final class BarkDestinationService {
  /// Fully-qualified name of the BarkDestinationService service.
  static const name = 'agents.v1.BarkDestinationService';

  static const listBarkDestinations = connect.Spec(
    '/$name/ListBarkDestinations',
    connect.StreamType.unary,
    agentsv1bark.ListBarkDestinationsRequest.new,
    agentsv1bark.ListBarkDestinationsResponse.new,
  );

  static const getBarkDestination = connect.Spec(
    '/$name/GetBarkDestination',
    connect.StreamType.unary,
    agentsv1bark.GetBarkDestinationRequest.new,
    agentsv1bark.GetBarkDestinationResponse.new,
  );

  /// CreateBarkDestination stores the Destination and its device key together.
  static const createBarkDestination = connect.Spec(
    '/$name/CreateBarkDestination',
    connect.StreamType.unary,
    agentsv1bark.CreateBarkDestinationRequest.new,
    agentsv1bark.CreateBarkDestinationResponse.new,
  );

  /// UpdateBarkDestination replaces the mutable fields (name, server URL,
  /// outbound switch, default push parameters). `key` is immutable and the
  /// device key is never touched; use RotateBarkDestinationCredential.
  static const updateBarkDestination = connect.Spec(
    '/$name/UpdateBarkDestination',
    connect.StreamType.unary,
    agentsv1bark.UpdateBarkDestinationRequest.new,
    agentsv1bark.UpdateBarkDestinationResponse.new,
  );

  /// DeleteBarkDestination refuses while any Notify Group in the workspace still
  /// references the Destination.
  static const deleteBarkDestination = connect.Spec(
    '/$name/DeleteBarkDestination',
    connect.StreamType.unary,
    agentsv1bark.DeleteBarkDestinationRequest.new,
    agentsv1bark.DeleteBarkDestinationResponse.new,
  );

  /// RotateBarkDestinationCredential replaces the stored device key. The new
  /// key is write-only.
  static const rotateBarkDestinationCredential = connect.Spec(
    '/$name/RotateBarkDestinationCredential',
    connect.StreamType.unary,
    agentsv1bark.RotateBarkDestinationCredentialRequest.new,
    agentsv1bark.RotateBarkDestinationCredentialResponse.new,
  );

  /// SendBarkTestMessage pushes a test notification to the Destination. It is
  /// the explicit action that proves the endpoint works: creating a Destination
  /// never sends anything.
  static const sendBarkTestMessage = connect.Spec(
    '/$name/SendBarkTestMessage',
    connect.StreamType.unary,
    agentsv1bark.SendBarkTestMessageRequest.new,
    agentsv1bark.SendBarkTestMessageResponse.new,
  );
}
