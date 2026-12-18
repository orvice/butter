// This is a generated file - do not edit.
//
// Generated from agents/v1/bark.proto.

// @dart = 3.3

// ignore_for_file: annotate_overrides, camel_case_types, comment_references
// ignore_for_file: constant_identifier_names
// ignore_for_file: curly_braces_in_flow_control_structures
// ignore_for_file: deprecated_member_use_from_same_package, library_prefixes
// ignore_for_file: non_constant_identifier_names, prefer_relative_imports

import 'dart:async' as $async;
import 'dart:core' as $core;

import 'package:protobuf/protobuf.dart' as $pb;

import 'bark.pb.dart' as $1;
import 'bark.pbjson.dart';

export 'bark.pb.dart';

abstract class BarkDestinationServiceBase extends $pb.GeneratedService {
  $async.Future<$1.ListBarkDestinationsResponse> listBarkDestinations(
      $pb.ServerContext ctx, $1.ListBarkDestinationsRequest request);
  $async.Future<$1.GetBarkDestinationResponse> getBarkDestination(
      $pb.ServerContext ctx, $1.GetBarkDestinationRequest request);
  $async.Future<$1.CreateBarkDestinationResponse> createBarkDestination(
      $pb.ServerContext ctx, $1.CreateBarkDestinationRequest request);
  $async.Future<$1.UpdateBarkDestinationResponse> updateBarkDestination(
      $pb.ServerContext ctx, $1.UpdateBarkDestinationRequest request);
  $async.Future<$1.DeleteBarkDestinationResponse> deleteBarkDestination(
      $pb.ServerContext ctx, $1.DeleteBarkDestinationRequest request);
  $async.Future<$1.RotateBarkDestinationCredentialResponse>
      rotateBarkDestinationCredential($pb.ServerContext ctx,
          $1.RotateBarkDestinationCredentialRequest request);
  $async.Future<$1.SendBarkTestMessageResponse> sendBarkTestMessage(
      $pb.ServerContext ctx, $1.SendBarkTestMessageRequest request);

  $pb.GeneratedMessage createRequest($core.String methodName) {
    switch (methodName) {
      case 'ListBarkDestinations':
        return $1.ListBarkDestinationsRequest();
      case 'GetBarkDestination':
        return $1.GetBarkDestinationRequest();
      case 'CreateBarkDestination':
        return $1.CreateBarkDestinationRequest();
      case 'UpdateBarkDestination':
        return $1.UpdateBarkDestinationRequest();
      case 'DeleteBarkDestination':
        return $1.DeleteBarkDestinationRequest();
      case 'RotateBarkDestinationCredential':
        return $1.RotateBarkDestinationCredentialRequest();
      case 'SendBarkTestMessage':
        return $1.SendBarkTestMessageRequest();
      default:
        throw $core.ArgumentError('Unknown method: $methodName');
    }
  }

  $async.Future<$pb.GeneratedMessage> handleCall($pb.ServerContext ctx,
      $core.String methodName, $pb.GeneratedMessage request) {
    switch (methodName) {
      case 'ListBarkDestinations':
        return listBarkDestinations(
            ctx, request as $1.ListBarkDestinationsRequest);
      case 'GetBarkDestination':
        return getBarkDestination(ctx, request as $1.GetBarkDestinationRequest);
      case 'CreateBarkDestination':
        return createBarkDestination(
            ctx, request as $1.CreateBarkDestinationRequest);
      case 'UpdateBarkDestination':
        return updateBarkDestination(
            ctx, request as $1.UpdateBarkDestinationRequest);
      case 'DeleteBarkDestination':
        return deleteBarkDestination(
            ctx, request as $1.DeleteBarkDestinationRequest);
      case 'RotateBarkDestinationCredential':
        return rotateBarkDestinationCredential(
            ctx, request as $1.RotateBarkDestinationCredentialRequest);
      case 'SendBarkTestMessage':
        return sendBarkTestMessage(
            ctx, request as $1.SendBarkTestMessageRequest);
      default:
        throw $core.ArgumentError('Unknown method: $methodName');
    }
  }

  $core.Map<$core.String, $core.dynamic> get $json =>
      BarkDestinationServiceBase$json;
  $core.Map<$core.String, $core.Map<$core.String, $core.dynamic>>
      get $messageJson => BarkDestinationServiceBase$messageJson;
}
