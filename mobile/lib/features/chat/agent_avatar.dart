import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';

import '../../gen/agents/v1/agent.pb.dart';

/// The icon configured for [agent], under the metadata keys the web dashboard
/// reads, or null when there is none this App may load: only an absolute
/// `https` address (`http` in debug builds, like the server address).
///
/// The address is part of the agent's configuration. Nothing a model writes
/// into a reply ever gets here; images in replies stay unfetched.
Uri? agentIconUri(Agent? agent) {
  if (agent == null) return null;
  final icon = agent.metadata['icon_url']?.trim() ?? '';
  final value = icon.isNotEmpty
      ? icon
      : agent.metadata['avatar_url']?.trim() ?? '';
  final uri = Uri.tryParse(value);
  if (uri == null || uri.host.isEmpty || uri.userInfo.isNotEmpty) return null;
  return uri.isScheme('https') || (kDebugMode && uri.isScheme('http'))
      ? uri
      : null;
}

/// An agent's icon, or the initial of its name while the icon loads, when it
/// cannot be loaded and when there is none. Decorative: the name is always
/// shown next to it, so a screen reader skips it.
class AgentAvatar extends StatelessWidget {
  const AgentAvatar({
    super.key,
    required this.name,
    this.icon,
    this.radius = 20,
  });
  final String name;
  final Uri? icon;
  final double radius;

  @override
  Widget build(BuildContext context) {
    final trimmed = name.trim();
    final initial = CircleAvatar(
      radius: radius,
      child: Text(
        trimmed.isEmpty ? '?' : trimmed.characters.first.toUpperCase(),
        // The circle does not grow with the system's text size.
        textScaler: TextScaler.noScaling,
        style: TextStyle(fontSize: radius * 1.1),
      ),
    );
    final uri = icon;
    if (uri == null) return ExcludeSemantics(child: initial);
    final size = radius * 2;
    return ExcludeSemantics(
      child: ClipOval(
        child: Image.network(
          uri.toString(),
          width: size,
          height: size,
          fit: BoxFit.cover,
          // Decoded at the size it is drawn: an icon may be a large photo.
          cacheWidth: (size * MediaQuery.devicePixelRatioOf(context)).ceil(),
          // A new address shows its own initial first, never the old icon.
          key: ValueKey(uri),
          frameBuilder: (_, child, frame, sync) =>
              sync || frame != null ? child : initial,
          errorBuilder: (_, _, _) => initial,
        ),
      ),
    );
  }
}
