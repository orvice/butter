//
//  Generated code. Do not modify.
//  source: agents/v1/bark.proto
//

import "package:connectrpc/connect.dart" as connect;
import "bark.pb.dart" as agentsv1bark;
import "bark.connect.spec.dart" as specs;

/// BarkDestinationService manages the workspace's Bark Destinations.
extension type BarkDestinationServiceClient (connect.Transport _transport) {
  Future<agentsv1bark.ListBarkDestinationsResponse> listBarkDestinations(
    agentsv1bark.ListBarkDestinationsRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.BarkDestinationService.listBarkDestinations,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  Future<agentsv1bark.GetBarkDestinationResponse> getBarkDestination(
    agentsv1bark.GetBarkDestinationRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.BarkDestinationService.getBarkDestination,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// CreateBarkDestination stores the Destination and its device key together.
  Future<agentsv1bark.CreateBarkDestinationResponse> createBarkDestination(
    agentsv1bark.CreateBarkDestinationRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.BarkDestinationService.createBarkDestination,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// UpdateBarkDestination replaces the mutable fields (name, server URL,
  /// outbound switch, default push parameters). `key` is immutable and the
  /// device key is never touched; use RotateBarkDestinationCredential.
  Future<agentsv1bark.UpdateBarkDestinationResponse> updateBarkDestination(
    agentsv1bark.UpdateBarkDestinationRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.BarkDestinationService.updateBarkDestination,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// DeleteBarkDestination refuses while any Notify Group in the workspace still
  /// references the Destination.
  Future<agentsv1bark.DeleteBarkDestinationResponse> deleteBarkDestination(
    agentsv1bark.DeleteBarkDestinationRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.BarkDestinationService.deleteBarkDestination,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// RotateBarkDestinationCredential replaces the stored device key. The new
  /// key is write-only.
  Future<agentsv1bark.RotateBarkDestinationCredentialResponse> rotateBarkDestinationCredential(
    agentsv1bark.RotateBarkDestinationCredentialRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.BarkDestinationService.rotateBarkDestinationCredential,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }

  /// SendBarkTestMessage pushes a test notification to the Destination. It is
  /// the explicit action that proves the endpoint works: creating a Destination
  /// never sends anything.
  Future<agentsv1bark.SendBarkTestMessageResponse> sendBarkTestMessage(
    agentsv1bark.SendBarkTestMessageRequest input, {
    connect.Headers? headers,
    connect.AbortSignal? signal,
    Function(connect.Headers)? onHeader,
    Function(connect.Headers)? onTrailer,
  }) {
    return connect.Client(_transport).unary(
      specs.BarkDestinationService.sendBarkTestMessage,
      input,
      signal: signal,
      headers: headers,
      onHeader: onHeader,
      onTrailer: onTrailer,
    );
  }
}
