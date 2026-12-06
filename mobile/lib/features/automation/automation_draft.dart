import 'dart:convert';

import 'package:fixnum/fixnum.dart';
import 'package:protobuf/well_known_types/google/protobuf/duration.pb.dart'
    as pbd;

import '../../core/automation_errors.dart';
import '../../gen/agents/v1/automation.pb.dart';

class ConditionDraft {
  ConditionDraft({
    this.selector = '',
    this.operator =
        AutomationConditionOperator.AUTOMATION_CONDITION_OPERATOR_EQUALS,
    this.value = '',
  });

  String selector;
  AutomationConditionOperator operator;
  String value;

  factory ConditionDraft.fromProto(AutomationCondition c) => ConditionDraft(
    selector: c.selector,
    operator: c.operator,
    value: c.value,
  );

  AutomationCondition toProto() => AutomationCondition(
    selector: selector.trim(),
    operator: operator,
    value: value,
  );

  String? validate() =>
      selector.trim().isEmpty ? 'Condition selector is required.' : null;
}

class StepDraft {
  StepDraft({
    this.name = '',
    this.type = AutomationStepType.AUTOMATION_STEP_TYPE_CALL_WEBHOOK,
  });

  String name;
  AutomationStepType type;

  /// The stored step this draft was read from; fields the form does not edit
  /// (step policy, webhook headers, ...) are carried over from it.
  AutomationStep? source;
  String agentId = '';
  String agentInput = '';
  String modelOverride = '';
  String webhookUrl = '';
  String webhookMethod = 'POST';
  String webhookPayloadJson = '';
  String notifyGroupName = '';
  String notifyTitle = '';
  String notifyMessage = '';

  factory StepDraft.fromProto(AutomationStep s) {
    final d = StepDraft(name: s.name, type: s.type)..source = s.deepCopy();
    if (s.hasInvokeAgent()) {
      d.agentId = s.invokeAgent.agentId;
      d.agentInput = s.invokeAgent.input;
      d.modelOverride = s.invokeAgent.modelOverride;
    }
    if (s.hasCallWebhook()) {
      d.webhookUrl = s.callWebhook.url;
      d.webhookMethod = s.callWebhook.method.isEmpty
          ? 'POST'
          : s.callWebhook.method;
      d.webhookPayloadJson = s.callWebhook.payloadJson;
    }
    if (s.hasSendNotifyGroup()) {
      d.notifyGroupName = s.sendNotifyGroup.notifyGroupName;
      d.notifyTitle = s.sendNotifyGroup.title;
      d.notifyMessage = s.sendNotifyGroup.message;
    }
    return d;
  }

  AutomationStep toProto() {
    final src = source;
    final s = src?.deepCopy() ?? AutomationStep();
    s
      ..name = name.trim()
      ..type = type;
    switch (type) {
      case AutomationStepType.AUTOMATION_STEP_TYPE_INVOKE_AGENT:
        final step = src != null && src.hasInvokeAgent()
            ? src.invokeAgent.deepCopy()
            : AutomationInvokeAgentStep();
        step
          ..agentId = agentId.trim()
          ..input = agentInput
          ..modelOverride = modelOverride.trim();
        s.invokeAgent = step;
      case AutomationStepType.AUTOMATION_STEP_TYPE_CALL_WEBHOOK:
        final step = src != null && src.hasCallWebhook()
            ? src.callWebhook.deepCopy()
            : AutomationCallWebhookStep();
        step
          ..url = webhookUrl.trim()
          ..method = webhookMethod.trim().isEmpty
              ? 'POST'
              : webhookMethod.trim()
          ..payloadJson = webhookPayloadJson;
        s.callWebhook = step;
      case AutomationStepType.AUTOMATION_STEP_TYPE_SEND_NOTIFY_GROUP:
        final step = src != null && src.hasSendNotifyGroup()
            ? src.sendNotifyGroup.deepCopy()
            : AutomationSendNotifyGroupStep();
        step
          ..notifyGroupName = notifyGroupName.trim()
          ..title = notifyTitle
          ..message = notifyMessage;
        s.sendNotifyGroup = step;
      default:
        break;
    }
    return s;
  }

  String? validate() {
    if (name.trim().isEmpty) return 'Step name is required.';
    switch (type) {
      case AutomationStepType.AUTOMATION_STEP_TYPE_INVOKE_AGENT:
        if (agentId.trim().isEmpty) return 'Choose an Agent for this step.';
      case AutomationStepType.AUTOMATION_STEP_TYPE_CALL_WEBHOOK:
        if (webhookUrl.trim().isEmpty) return 'Webhook URL is required.';
        if (webhookPayloadJson.trim().isNotEmpty) {
          try {
            jsonDecode(webhookPayloadJson);
          } catch (_) {
            return 'Webhook payload must be valid JSON.';
          }
        }
      case AutomationStepType.AUTOMATION_STEP_TYPE_SEND_NOTIFY_GROUP:
        if (notifyGroupName.trim().isEmpty) {
          return 'Choose a Notify Group for this step.';
        }
      default:
        return 'Choose a step type.';
    }
    return null;
  }
}

class AutomationDraft {
  AutomationDraft.create()
    : base = null,
      triggerType = AutomationTriggerType.AUTOMATION_TRIGGER_TYPE_MANUAL {
    _initial = snapshot();
  }

  AutomationDraft.edit(Automation a) : base = a.deepCopy() {
    name = a.name;
    enabled = a.enabled;
    if (a.hasTrigger()) {
      triggerType = a.trigger.type;
      schedule = a.trigger.schedule.schedule;
      timezone = a.trigger.schedule.timezone;
    }
    conditions.addAll(a.conditions.map(ConditionDraft.fromProto));
    steps.addAll(a.steps.map(StepDraft.fromProto));
    if (a.hasPolicy()) {
      if (a.policy.hasTimeout()) {
        timeoutSeconds = a.policy.timeout.seconds.toString();
      }
      if (a.policy.hasRetry()) {
        retryMaxAttempts = a.policy.retry.maxAttempts.toString();
        if (a.policy.retry.hasBackoff()) {
          retryBackoffSeconds = a.policy.retry.backoff.seconds.toString();
        }
      }
      concurrency = a.policy.concurrency;
      if (a.policy.maxOutputBytes != 0) {
        maxOutputBytes = a.policy.maxOutputBytes.toString();
      }
    }
    metadata.addAll(a.metadata);
    if (a.hasDelivery()) {
      deliveryType = a.delivery.type;
      deliveryWebhookUrl = a.delivery.webhookUrl;
      deliveryNotifyGroup = a.delivery.notifyGroupName;
      deliveryTelegramDestinationId = a.delivery.telegramDestinationId;
    }
    notifyOn = a.notifyOn;
    _initial = snapshot();
  }

  final Automation? base;
  bool get isCreate => base == null;

  /// True when everything stored is something this form edits: a manual or
  /// schedule trigger, no conditions, and only built-in step kinds. Anything
  /// else is still saved safely (it is carried over untouched), but the
  /// detail page says so.
  bool get isSimpleEditable {
    final b = base;
    if (b == null) return true;
    final type = b.hasTrigger()
        ? b.trigger.type
        : AutomationTriggerType.AUTOMATION_TRIGGER_TYPE_MANUAL;
    return automationTriggerUsable(type) &&
        b.conditions.isEmpty &&
        b.steps.every(
          (s) => s.type != AutomationStepType.AUTOMATION_STEP_TYPE_UNSPECIFIED,
        );
  }

  String name = '';
  bool enabled = true;
  AutomationTriggerType triggerType =
      AutomationTriggerType.AUTOMATION_TRIGGER_TYPE_MANUAL;
  String schedule = '@daily';
  String timezone = '';
  final List<ConditionDraft> conditions = [];
  final List<StepDraft> steps = [];
  String timeoutSeconds = '';
  String retryMaxAttempts = '0';
  String retryBackoffSeconds = '0';
  AutomationConcurrencyPolicy concurrency =
      AutomationConcurrencyPolicy.AUTOMATION_CONCURRENCY_POLICY_SKIP;
  String maxOutputBytes = '';
  final Map<String, String> metadata = {};
  AutomationDeliveryType deliveryType =
      AutomationDeliveryType.AUTOMATION_DELIVERY_TYPE_UNSPECIFIED;
  String deliveryWebhookUrl = '';
  String deliveryNotifyGroup = '';
  String deliveryTelegramDestinationId = '';
  AutomationNotifyOn notifyOn =
      AutomationNotifyOn.AUTOMATION_NOTIFY_ON_UNSPECIFIED;

  late final String _initial;

  String snapshot() => [
    name,
    enabled.toString(),
    triggerType.value.toString(),
    schedule,
    timezone,
    for (final c in conditions) '${c.selector}|${c.operator.value}|${c.value}',
    for (final s in steps) '${s.name}|${s.type.value}|${s.webhookUrl}',
    timeoutSeconds,
    retryMaxAttempts,
    concurrency.value.toString(),
    maxOutputBytes,
    for (final e in metadata.entries) '${e.key}\u0001${e.value}',
    deliveryType.value.toString(),
    deliveryWebhookUrl,
    deliveryNotifyGroup,
    deliveryTelegramDestinationId,
    notifyOn.value.toString(),
    for (final s in steps)
      '${s.agentId}|${s.agentInput}|${s.modelOverride}|${s.notifyGroupName}',
    retryBackoffSeconds,
  ].join('\u0000');

  bool get dirty => snapshot() != _initial;

  String? validate() {
    if (name.trim().isEmpty) return 'Name is required.';
    if (!automationTriggerUsable(triggerType)) {
      return 'This trigger type is not available on the server yet.';
    }
    if (triggerType == AutomationTriggerType.AUTOMATION_TRIGGER_TYPE_SCHEDULE &&
        schedule.trim().isEmpty) {
      return 'Schedule expression is required.';
    }
    for (final c in conditions) {
      final err = c.validate();
      if (err != null) return err;
    }
    final deliveryErr = _validateDelivery();
    if (deliveryErr != null) return deliveryErr;
    if (steps.isEmpty) return 'Add at least one step.';
    final names = <String>{};
    for (final s in steps) {
      final err = s.validate();
      if (err != null) return err;
      if (!names.add(s.name.trim())) {
        return 'Step names must be unique.';
      }
    }
    return null;
  }

  String? _validateDelivery() => switch (deliveryType) {
    AutomationDeliveryType.AUTOMATION_DELIVERY_TYPE_WEBHOOK =>
      deliveryWebhookUrl.trim().isEmpty
          ? 'Delivery webhook URL is required.'
          : null,
    AutomationDeliveryType.AUTOMATION_DELIVERY_TYPE_NOTIFY_GROUP =>
      deliveryNotifyGroup.trim().isEmpty
          ? 'Choose a Notify Group for delivery.'
          : null,
    AutomationDeliveryType.AUTOMATION_DELIVERY_TYPE_TELEGRAM_DESTINATION =>
      deliveryTelegramDestinationId.trim().isEmpty
          ? 'Choose a Telegram Destination for delivery.'
          : null,
    _ => null,
  };

  /// The automation to store. An edit starts from a copy of the stored
  /// definition, so fields this form does not show (webhook and event trigger
  /// settings, step policy, webhook headers, ...) are kept.
  Automation build() {
    final a = base?.deepCopy() ?? Automation();
    a
      ..name = name.trim()
      ..enabled = enabled
      ..metadata.clear()
      ..metadata.addAll(metadata)
      ..notifyOn = notifyOn;

    final trigger = a.hasTrigger() ? a.trigger : AutomationTrigger();
    trigger.type = triggerType;
    if (triggerType == AutomationTriggerType.AUTOMATION_TRIGGER_TYPE_SCHEDULE) {
      final sched = trigger.hasSchedule()
          ? trigger.schedule
          : AutomationScheduleTrigger();
      sched
        ..schedule = schedule.trim()
        ..timezone = timezone.trim();
      trigger.schedule = sched;
    }
    a.trigger = trigger;

    a.conditions
      ..clear()
      ..addAll(conditions.map((c) => c.toProto()));
    a.steps
      ..clear()
      ..addAll(steps.map((s) => s.toProto()));

    final policy = a.hasPolicy() ? a.policy : AutomationPolicy();
    policy.concurrency = concurrency;
    final sec = int.tryParse(timeoutSeconds.trim());
    if (sec != null && sec > 0) {
      policy.timeout = pbd.Duration(seconds: Int64(sec));
    } else {
      policy.clearTimeout();
    }
    final attempts = int.tryParse(retryMaxAttempts.trim()) ?? 0;
    final backoff = int.tryParse(retryBackoffSeconds.trim()) ?? 0;
    if (attempts > 0 || backoff > 0) {
      final retry = policy.hasRetry() ? policy.retry : AutomationRetryPolicy();
      retry.maxAttempts = attempts;
      if (backoff > 0) {
        retry.backoff = pbd.Duration(seconds: Int64(backoff));
      } else {
        retry.clearBackoff();
      }
      policy.retry = retry;
    } else {
      policy.clearRetry();
    }
    final maxOut = int.tryParse(maxOutputBytes.trim());
    if (maxOut != null && maxOut > 0) {
      policy.maxOutputBytes = maxOut;
    } else {
      policy.clearMaxOutputBytes();
    }
    a.policy = policy;

    if (deliveryType ==
        AutomationDeliveryType.AUTOMATION_DELIVERY_TYPE_UNSPECIFIED) {
      a.clearDelivery();
    } else {
      a.delivery = AutomationDelivery(
        type: deliveryType,
        webhookUrl:
            deliveryType ==
                AutomationDeliveryType.AUTOMATION_DELIVERY_TYPE_WEBHOOK
            ? deliveryWebhookUrl.trim()
            : '',
        notifyGroupName:
            deliveryType ==
                AutomationDeliveryType.AUTOMATION_DELIVERY_TYPE_NOTIFY_GROUP
            ? deliveryNotifyGroup.trim()
            : '',
        telegramDestinationId:
            deliveryType ==
                AutomationDeliveryType
                    .AUTOMATION_DELIVERY_TYPE_TELEGRAM_DESTINATION
            ? deliveryTelegramDestinationId.trim()
            : '',
      );
    }
    return a;
  }
}

String automationStepTypeLabel(AutomationStepType t) => switch (t) {
  AutomationStepType.AUTOMATION_STEP_TYPE_INVOKE_AGENT => 'Invoke Agent',
  AutomationStepType.AUTOMATION_STEP_TYPE_CALL_WEBHOOK => 'Call webhook',
  AutomationStepType.AUTOMATION_STEP_TYPE_SEND_NOTIFY_GROUP =>
    'Send Notify Group',
  _ => 'Unspecified',
};

String automationConditionOperatorLabel(
  AutomationConditionOperator o,
) => switch (o) {
  AutomationConditionOperator.AUTOMATION_CONDITION_OPERATOR_EQUALS => 'Equals',
  AutomationConditionOperator.AUTOMATION_CONDITION_OPERATOR_NOT_EQUALS =>
    'Not equals',
  AutomationConditionOperator.AUTOMATION_CONDITION_OPERATOR_CONTAINS =>
    'Contains',
  AutomationConditionOperator.AUTOMATION_CONDITION_OPERATOR_REGEX_MATCH =>
    'Regex match',
  AutomationConditionOperator.AUTOMATION_CONDITION_OPERATOR_EXISTS => 'Exists',
  AutomationConditionOperator.AUTOMATION_CONDITION_OPERATOR_NOT_EXISTS =>
    'Not exists',
  _ => 'Unspecified',
};

String automationDeliveryTypeLabel(AutomationDeliveryType t) => switch (t) {
  AutomationDeliveryType.AUTOMATION_DELIVERY_TYPE_LOG => 'Log only',
  AutomationDeliveryType.AUTOMATION_DELIVERY_TYPE_WEBHOOK => 'Webhook',
  AutomationDeliveryType.AUTOMATION_DELIVERY_TYPE_NOTIFY_GROUP =>
    'Notify Group',
  AutomationDeliveryType.AUTOMATION_DELIVERY_TYPE_TELEGRAM_DESTINATION =>
    'Telegram Destination',
  _ => 'None',
};

String automationNotifyOnLabel(AutomationNotifyOn n) => switch (n) {
  AutomationNotifyOn.AUTOMATION_NOTIFY_ON_ALWAYS => 'Always',
  AutomationNotifyOn.AUTOMATION_NOTIFY_ON_FAILURE => 'On failure',
  AutomationNotifyOn.AUTOMATION_NOTIFY_ON_SUCCESS => 'On success',
  _ => 'Server default',
};
