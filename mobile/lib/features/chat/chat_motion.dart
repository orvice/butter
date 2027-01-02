import 'dart:math' as math;
import 'dart:ui';

import 'package:flutter/material.dart';

import 'chat_theme.dart';

// How things move in Chat. Something that changes does so where it is: the old
// state blurs out while the new one comes into focus, fast enough never to be
// waited for. With the system's "reduce motion" all of it happens at once.

const _swap = Duration(milliseconds: 160);
const _settle = Duration(milliseconds: 240);
const _curve = Curves.easeOutCubic;

bool _still(BuildContext context) => MediaQuery.disableAnimationsOf(context);

Duration swapDuration(BuildContext context) =>
    _still(context) ? Duration.zero : _swap;

Duration settleDuration(BuildContext context) =>
    _still(context) ? Duration.zero : _settle;

Widget _focus(Animation<double> animation, Widget child, double blur) =>
    AnimatedBuilder(
      animation: animation,
      child: child,
      builder: (context, child) {
        final t = animation.value.clamp(0.0, 1.0);
        final sigma = blur * (1 - t);
        return Opacity(
          opacity: t,
          child: ImageFiltered(
            enabled: sigma > 0.05,
            imageFilter: ImageFilter.blur(
              sigmaX: sigma,
              sigmaY: sigma,
              tileMode: TileMode.decal,
            ),
            child: child,
          ),
        );
      },
    );

/// Grows and shrinks with [child] instead of jumping.
class SmoothSize extends StatelessWidget {
  const SmoothSize({super.key, required this.child, required this.alignment});
  final Widget child;
  final Alignment alignment;

  @override
  Widget build(BuildContext context) => _still(context)
      ? child // AnimatedSize cannot do with no duration at all.
      : AnimatedSize(
          duration: _swap,
          curve: _curve,
          alignment: alignment,
          clipBehavior: Clip.none,
          child: child,
        );
}

/// Swaps [child] in place when its key changes, and grows or shrinks to fit it.
class FocusSwitcher extends StatelessWidget {
  const FocusSwitcher({
    super.key,
    required this.child,
    this.alignment = Alignment.centerLeft,
    this.fillsWidth = false,
  });
  final Widget child;
  final Alignment alignment;

  /// Whether the children are as wide as there is room, not as their content.
  final bool fillsWidth;

  @override
  Widget build(BuildContext context) {
    if (_still(context)) return child;
    return SmoothSize(
      alignment: alignment,
      child: AnimatedSwitcher(
        duration: _swap,
        switchInCurve: _curve,
        switchOutCurve: _curve.flipped,
        transitionBuilder: (child, animation) => _focus(animation, child, 6),
        // What goes takes no room, so that the size is always the new one's, and
        // is no longer there for a screen reader or a finger.
        layoutBuilder: (current, previous) => Stack(
          alignment: alignment,
          clipBehavior: Clip.none,
          children: [
            for (final old in previous)
              Positioned(
                key: old.key,
                left: fillsWidth || alignment.x <= 0 ? 0 : null,
                right: fillsWidth || alignment.x > 0 ? 0 : null,
                child: IgnorePointer(child: ExcludeSemantics(child: old)),
              ),
            ?current,
          ],
        ),
        child: child,
      ),
    );
  }
}

/// Lets something new rise into the conversation, once.
class Entrance extends StatefulWidget {
  const Entrance({super.key, required this.animate, required this.child});
  final bool animate;
  final Widget child;
  @override
  State<Entrance> createState() => _EntranceState();
}

class _EntranceState extends State<Entrance>
    with SingleTickerProviderStateMixin {
  late final _controller = AnimationController(vsync: this, duration: _settle);
  late final _progress = CurvedAnimation(parent: _controller, curve: _curve);
  bool _begun = false;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (_begun) return;
    _begun = true;
    if (widget.animate && !_still(context)) {
      _controller.forward();
    } else {
      _controller.value = 1;
    }
  }

  @override
  void dispose() {
    _progress.dispose();
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => FadeTransition(
    opacity: _progress,
    child: AnimatedBuilder(
      animation: _progress,
      builder: (context, child) => Transform.translate(
        offset: Offset(0, 12 * (1 - _progress.value)),
        child: child,
      ),
      child: widget.child,
    ),
  );
}

/// Three bars that move while something is going on, and rest otherwise.
/// Decorative: the words next to it say what.
class PulseGlyph extends StatefulWidget {
  const PulseGlyph({super.key, required this.active, this.size = 14});
  final bool active;
  final double size;
  @override
  State<PulseGlyph> createState() => _PulseGlyphState();
}

class _PulseGlyphState extends State<PulseGlyph>
    with SingleTickerProviderStateMixin {
  late final _controller = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 1100),
  );

  void _update() {
    final run = widget.active && !_still(context);
    if (run && !_controller.isAnimating) _controller.repeat();
    if (!run && _controller.isAnimating) _controller.stop();
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _update();
  }

  @override
  void didUpdateWidget(PulseGlyph old) {
    super.didUpdateWidget(old);
    _update();
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return ExcludeSemantics(
      child: RepaintBoundary(
        child: CustomPaint(
          size: Size.square(widget.size),
          painter: _Bars(
            _controller,
            widget.active ? scheme.primary : scheme.onSurfaceVariant,
            moving: widget.active && !_still(context),
          ),
        ),
      ),
    );
  }
}

class _Bars extends CustomPainter {
  _Bars(this.time, this.color, {required this.moving}) : super(repaint: time);
  final Animation<double> time;
  final Color color;
  final bool moving;

  @override
  void paint(Canvas canvas, Size size) {
    final paint = Paint()
      ..color = color
      ..strokeWidth = size.width / 8
      ..strokeCap = StrokeCap.round;
    for (var i = 0; i < 3; i++) {
      final rest = i == 1 ? 0.9 : 0.5;
      final wave = math.sin((time.value - i * 0.18) * 2 * math.pi);
      final height = size.height * (moving ? 0.58 + 0.32 * wave : rest);
      final x = size.width * (0.2 + 0.3 * i);
      canvas.drawLine(
        Offset(x, (size.height - height) / 2),
        Offset(x, (size.height + height) / 2),
        paint,
      );
    }
  }

  @override
  bool shouldRepaint(_Bars old) => old.color != color || old.moving != moving;
}

/// Shows a choice above the bottom edge while the page behind it goes out of
/// focus but stays recognizable.
Future<T?> showFocusPanel<T>(
  BuildContext context, {
  required WidgetBuilder builder,
}) => Navigator.push<T>(context, _FocusPanelRoute<T>(builder));

class _FocusPanelRoute<T> extends PopupRoute<T> {
  _FocusPanelRoute(this.builder);
  final WidgetBuilder builder;

  @override
  Color? get barrierColor => null; // drawn below, with the blur
  @override
  bool get barrierDismissible => true;
  @override
  String get barrierLabel => 'Close';
  @override
  Duration get transitionDuration => _settle;
  @override
  Duration get reverseTransitionDuration => _swap;

  @override
  Widget buildPage(
    BuildContext context,
    Animation<double> animation,
    Animation<double> secondaryAnimation,
  ) => ChatTheme(
    child: Builder(
      builder: (context) {
        final canvas = Theme.of(context).colorScheme.surface;
        final progress = _still(context)
            ? kAlwaysCompleteAnimation
            : CurvedAnimation(
                parent: animation,
                curve: _curve,
                reverseCurve: _curve.flipped,
              );
        return Stack(
          children: [
            Positioned.fill(
              child: IgnorePointer(
                child: AnimatedBuilder(
                  animation: progress,
                  builder: (context, _) => BackdropFilter(
                    filter: ImageFilter.blur(
                      sigmaX: 14 * progress.value,
                      sigmaY: 14 * progress.value,
                    ),
                    child: ColoredBox(
                      color: canvas.withValues(alpha: 0.72 * progress.value),
                    ),
                  ),
                ),
              ),
            ),
            Align(
              alignment: Alignment.bottomCenter,
              child: AnimatedBuilder(
                animation: progress,
                child: Material(
                  type: MaterialType.transparency,
                  child: builder(context),
                ),
                builder: (context, child) => Transform.translate(
                  offset: Offset(0, 24 * (1 - progress.value)),
                  child: _focus(progress, child!, 8),
                ),
              ),
            ),
          ],
        );
      },
    ),
  );
}
