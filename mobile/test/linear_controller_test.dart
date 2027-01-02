import 'package:butter_mobile/core/butter_api.dart';
import 'package:butter_mobile/core/linear_errors.dart';
import 'package:butter_mobile/gen/agents/v1/linear.pb.dart';
import 'package:connectrpc/connect.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('revision conflict maps to reload message', () {
    expect(
      linearFailureMessage(
        ConnectException(Code.aborted, 'revision'),
        LinearOperation.update,
      ),
      contains('Reload'),
    );
  });

  test('ambiguous write flagged unknown', () {
    expect(
      linearWriteOutcomeUnknown(ConnectException(Code.unavailable, 'gone')),
      isTrue,
    );
  });

  test('shows the address in use, and the own one of an older server', () {
    final own = LinearSettings(publicBaseUrl: 'https://own.example');
    expect(linearBaseUrl(GetLinearSettingsResponse()), isNull);
    expect(
      linearBaseUrl(GetLinearSettingsResponse(settings: own)),
      'https://own.example',
    );
    expect(
      linearBaseUrl(
        GetLinearSettingsResponse(effectiveBaseUrl: 'https://all.example'),
      ),
      'https://all.example',
    );
  });
}
