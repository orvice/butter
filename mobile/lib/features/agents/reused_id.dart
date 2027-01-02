import 'package:flutter/material.dart';

/// Tells that a new Agent has the ID of one that was deleted for good, and so
/// continues what is stored under it.
void showReusedId(BuildContext context, String id) {
  final notice = Text(
    'A deleted Agent had the ID "$id". The new Agent continues its run history and memories, and its content in Git if there is any.',
  );
  ScaffoldMessenger.of(context).showSnackBar(
    SnackBar(duration: const Duration(seconds: 15), content: notice),
  );
}
