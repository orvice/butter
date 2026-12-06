import 'package:butter_mobile/core/automation_errors.dart';
import 'package:butter_mobile/features/automation/automation_draft.dart';
import 'package:butter_mobile/gen/agents/v1/automation.pb.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('rejects unwired trigger types', () {
    final d = AutomationDraft.create()
      ..name = 'x'
      ..triggerType = AutomationTriggerType.AUTOMATION_TRIGGER_TYPE_WEBHOOK
      ..steps.add(StepDraft(name: 'a'));
    expect(d.validate(), contains('not available'));
  });

  test('manual trigger with webhook step validates', () {
    final d = AutomationDraft.create()
      ..name = 'flow'
      ..steps.add(
        StepDraft(name: 'hook')..webhookUrl = 'https://example.test/h',
      );
    expect(d.validate(), isNull);
    expect(
      d.build().trigger.type,
      AutomationTriggerType.AUTOMATION_TRIGGER_TYPE_MANUAL,
    );
  });

  test('automationTriggerUsable matches server', () {
    expect(
      automationTriggerUsable(
        AutomationTriggerType.AUTOMATION_TRIGGER_TYPE_MANUAL,
      ),
      isTrue,
    );
    expect(
      automationTriggerUsable(
        AutomationTriggerType.AUTOMATION_TRIGGER_TYPE_DAEMON_EVENT,
      ),
      isFalse,
    );
  });

  Automation stored() => (Automation(
    name: 'nightly',
    enabled: true,
    version: 'v7',
    workspaceId: 'ws',
    notifyOn: AutomationNotifyOn.AUTOMATION_NOTIFY_ON_FAILURE,
    trigger: AutomationTrigger(
      type: AutomationTriggerType.AUTOMATION_TRIGGER_TYPE_SCHEDULE,
      schedule: AutomationScheduleTrigger(
        schedule: '0 3 * * *',
        timezone: 'Asia/Tokyo',
      ),
    ),
    conditions: [AutomationCondition(selector: 'event.kind', value: 'x')],
    delivery: AutomationDelivery(
      type:
          AutomationDeliveryType.AUTOMATION_DELIVERY_TYPE_TELEGRAM_DESTINATION,
      telegramDestinationId: 'dest-1',
    ),
    steps: [
      AutomationStep(
        name: 'ask',
        type: AutomationStepType.AUTOMATION_STEP_TYPE_INVOKE_AGENT,
        invokeAgent: AutomationInvokeAgentStep(
          agentId: 'agent-1',
          input: 'hello',
          modelOverride: 'big',
        ),
        policy: AutomationPolicy(maxOutputBytes: 99),
      ),
    ],
  )..metadata['owner'] = 'ops');

  test('edit keeps the stored version and fields the form does not show', () {
    final d = AutomationDraft.edit(stored());
    expect(d.validate(), isNull);
    final built = d.build();
    expect(built.version, 'v7');
    expect(built.workspaceId, 'ws');
    expect(built.metadata['owner'], 'ops');
    expect(built.conditions.single.selector, 'event.kind');
    expect(built.notifyOn, AutomationNotifyOn.AUTOMATION_NOTIFY_ON_FAILURE);
    expect(built.delivery.telegramDestinationId, 'dest-1');
    expect(built.trigger.schedule.timezone, 'Asia/Tokyo');
    expect(built.steps.single.invokeAgent.modelOverride, 'big');
    expect(built.steps.single.policy.maxOutputBytes, 99);
  });

  test('edit applies changes on top of the stored definition', () {
    final d = AutomationDraft.edit(stored())
      ..schedule = '@hourly'
      ..deliveryType = AutomationDeliveryType.AUTOMATION_DELIVERY_TYPE_LOG
      ..notifyOn = AutomationNotifyOn.AUTOMATION_NOTIFY_ON_ALWAYS;
    d.steps.single.agentInput = 'changed';
    final built = d.build();
    expect(built.trigger.schedule.schedule, '@hourly');
    expect(
      built.delivery.type,
      AutomationDeliveryType.AUTOMATION_DELIVERY_TYPE_LOG,
    );
    expect(built.delivery.telegramDestinationId, isEmpty);
    expect(built.steps.single.invokeAgent.input, 'changed');
    expect(built.steps.single.invokeAgent.agentId, 'agent-1');
    expect(built.notifyOn, AutomationNotifyOn.AUTOMATION_NOTIFY_ON_ALWAYS);
    expect(d.dirty, isTrue);
  });

  test('delivery targets are required for their type', () {
    final d = AutomationDraft.edit(stored())
      ..deliveryType = AutomationDeliveryType.AUTOMATION_DELIVERY_TYPE_WEBHOOK
      ..deliveryWebhookUrl = '';
    expect(d.validate(), contains('webhook URL'));
  });

  test('conditions or other trigger kinds mark the form as not simple', () {
    expect(AutomationDraft.edit(stored()).isSimpleEditable, isFalse);
    final simple = stored()..conditions.clear();
    expect(AutomationDraft.edit(simple).isSimpleEditable, isTrue);
  });
}
