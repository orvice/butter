import '../../gen/agents/v1/agent.pb.dart';

class NotifyTargetDraft {
  NotifyTargetDraft({
    this.name = '',
    this.enabled = true,
    this.type = NotifyTargetType.NOTIFY_TARGET_TYPE_TELEGRAM,
  });

  String name;
  bool enabled;
  NotifyTargetType type;
  String telegramDestinationId = '';
  String larkWebhookUrl = '';
  String larkSecret = '';
  String discordWebhookUrl = '';
  String discordUsername = '';
  String discordAvatarUrl = '';
  String discordThreadId = '';
  String barkServerUrl = '';
  String barkDeviceKey = '';
  String barkGroup = '';
  String barkLevel = '';
  String barkSound = '';
  String barkIcon = '';
  String barkUrl = '';
  final Map<String, String> metadata = {};

  factory NotifyTargetDraft.fromProto(NotifyTarget t) {
    final d = NotifyTargetDraft(name: t.name, enabled: t.enabled, type: t.type);
    if (t.hasTelegram()) {
      d.telegramDestinationId = t.telegram.destinationId;
    }
    if (t.hasLark()) {
      d.larkWebhookUrl = t.lark.webhookUrl;
      d.larkSecret = t.lark.secret;
    }
    if (t.hasDiscord()) {
      d.discordWebhookUrl = t.discord.webhookUrl;
      d.discordUsername = t.discord.username;
      d.discordAvatarUrl = t.discord.avatarUrl;
      d.discordThreadId = t.discord.threadId;
    }
    if (t.hasBark()) {
      d.barkServerUrl = t.bark.serverUrl;
      d.barkDeviceKey = t.bark.deviceKey;
      d.barkGroup = t.bark.group;
      d.barkLevel = t.bark.level;
      d.barkSound = t.bark.sound;
      d.barkIcon = t.bark.icon;
      d.barkUrl = t.bark.url;
    }
    d.metadata.addAll(t.metadata);
    return d;
  }

  NotifyTarget toProto() {
    final t = NotifyTarget(name: name, enabled: enabled, type: type)
      ..metadata.addAll(metadata);
    switch (type) {
      case NotifyTargetType.NOTIFY_TARGET_TYPE_TELEGRAM:
        t.telegram = TelegramNotifyTarget(
          destinationId: telegramDestinationId.trim(),
        );
      case NotifyTargetType.NOTIFY_TARGET_TYPE_LARK_WEBHOOK:
        t.lark = LarkNotifyTarget(
          webhookUrl: larkWebhookUrl.trim(),
          secret: larkSecret.trim(),
        );
      case NotifyTargetType.NOTIFY_TARGET_TYPE_DISCORD_WEBHOOK:
        t.discord = DiscordNotifyTarget(
          webhookUrl: discordWebhookUrl.trim(),
          username: discordUsername.trim(),
          avatarUrl: discordAvatarUrl.trim(),
          threadId: discordThreadId.trim(),
        );
      case NotifyTargetType.NOTIFY_TARGET_TYPE_BARK:
        t.bark = BarkNotifyTarget(
          serverUrl: barkServerUrl.trim(),
          deviceKey: barkDeviceKey.trim(),
          group: barkGroup.trim(),
          level: barkLevel.trim(),
          sound: barkSound.trim(),
          icon: barkIcon.trim(),
          url: barkUrl.trim(),
        );
      default:
        break;
    }
    return t;
  }

  String? validate() {
    switch (type) {
      case NotifyTargetType.NOTIFY_TARGET_TYPE_TELEGRAM:
        if (telegramDestinationId.trim().isEmpty) {
          return 'Choose a Telegram Destination.';
        }
      case NotifyTargetType.NOTIFY_TARGET_TYPE_LARK_WEBHOOK:
        if (larkWebhookUrl.trim().isEmpty) {
          return 'Lark webhook URL is required.';
        }
      case NotifyTargetType.NOTIFY_TARGET_TYPE_DISCORD_WEBHOOK:
        if (discordWebhookUrl.trim().isEmpty) {
          return 'Discord webhook URL is required.';
        }
      case NotifyTargetType.NOTIFY_TARGET_TYPE_BARK:
        return _validateBark();
      default:
        return 'Choose a target type.';
    }
    return null;
  }

  String? _validateBark() {
    if (barkDeviceKey.trim().isEmpty) return 'Bark device key is required.';
    final server = barkServerUrl.trim();
    if (server.isNotEmpty && !_isHttpUrl(server)) {
      return 'Bark server URL must be an http or https URL.';
    }
    final level = barkLevel.trim();
    if (level.isNotEmpty && !barkLevels.contains(level)) {
      return 'Bark level must be one of ${barkLevels.join(', ')}.';
    }
    final icon = barkIcon.trim();
    if (icon.isNotEmpty && !_isHttpUrl(icon)) {
      return 'Bark icon must be an http or https URL.';
    }
    final click = barkUrl.trim();
    if (click.isNotEmpty && !(Uri.tryParse(click)?.hasScheme ?? false)) {
      return 'Bark click URL must include a scheme.';
    }
    return null;
  }

  /// Everything the user can edit on this target, for dirty detection.
  String snapshot() => [
    type.value,
    name,
    enabled,
    telegramDestinationId,
    larkWebhookUrl,
    larkSecret,
    discordWebhookUrl,
    discordUsername,
    discordAvatarUrl,
    discordThreadId,
    barkServerUrl,
    barkDeviceKey,
    barkGroup,
    barkLevel,
    barkSound,
    barkIcon,
    barkUrl,
  ].join('|');
}

/// Interruption levels Bark accepts for `level`.
const barkLevels = ['active', 'timeSensitive', 'passive', 'critical'];

bool _isHttpUrl(String raw) {
  final u = Uri.tryParse(raw);
  return u != null &&
      (u.scheme == 'http' || u.scheme == 'https') &&
      u.host.isNotEmpty;
}

/// Editable Notify Group form preserving unknown metadata.
class NotifyGroupDraft {
  NotifyGroupDraft.create() : base = null {
    _initial = snapshot();
  }

  NotifyGroupDraft.edit(NotifyGroup group) : base = group.deepCopy() {
    name = group.name;
    enabled = group.enabled;
    targets.addAll(group.targets.map(NotifyTargetDraft.fromProto));
    metadata.addAll(group.metadata);
    _initial = snapshot();
  }

  final NotifyGroup? base;
  bool get isCreate => base == null;

  String name = '';
  bool enabled = true;
  final List<NotifyTargetDraft> targets = [];
  final Map<String, String> metadata = {};

  late final String _initial;

  String snapshot() => [
    name,
    enabled.toString(),
    for (final t in targets) t.snapshot(),
    for (final e in metadata.entries) '${e.key}\u0001${e.value}',
  ].join('\u0000');

  bool get dirty => snapshot() != _initial;

  String? validate() {
    if (name.trim().isEmpty) return 'Name is required.';
    for (final t in targets) {
      final err = t.validate();
      if (err != null) return err;
    }
    return null;
  }

  NotifyGroup build() {
    final g = NotifyGroup(
      name: name.trim(),
      enabled: enabled,
      targets: targets.map((t) => t.toProto()),
    )..metadata.addAll(metadata);
    if (base != null) {
      g.workspaceId = base!.workspaceId;
    }
    return g;
  }
}

String notifyTargetTypeLabel(NotifyTargetType t) => switch (t) {
  NotifyTargetType.NOTIFY_TARGET_TYPE_TELEGRAM => 'Telegram',
  NotifyTargetType.NOTIFY_TARGET_TYPE_LARK_WEBHOOK => 'Lark Webhook',
  NotifyTargetType.NOTIFY_TARGET_TYPE_DISCORD_WEBHOOK => 'Discord Webhook',
  NotifyTargetType.NOTIFY_TARGET_TYPE_BARK => 'Bark',
  _ => 'Unspecified',
};
