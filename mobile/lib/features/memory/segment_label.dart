import 'package:flutter/material.dart';

/// The name of a segment, which shrinks at large text sizes: the segments
/// share the width evenly and would cut a longer word in two.
class SegmentLabel extends StatelessWidget {
  const SegmentLabel(this.text, {super.key});
  final String text;
  @override
  Widget build(BuildContext context) =>
      FittedBox(fit: BoxFit.scaleDown, child: Text(text, maxLines: 1));
}
