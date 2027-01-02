import 'package:flutter/material.dart';

/// Chat's own look: neutral surfaces that stay behind the words, and the App's
/// amber only where something is going on. It wraps every Chat page, panel and
/// dialog, so cards, forms and Markdown inside them follow it, too.
class ChatTheme extends StatelessWidget {
  const ChatTheme({super.key, required this.child});
  final Widget child;

  static const _light = (
    canvas: Color(0xFFFAFAFA),
    card: Color(0xFFFFFFFF),
    bubble: Color(0xFFECECEF),
    raised: Color(0xFFE2E2E6),
    line: Color(0x14000000),
    text: Color(0xFF18181B),
    quiet: Color(0xFF65656D),
    accent: Color(0xFF8A5A00),
  );
  static const _dark = (
    canvas: Color(0xFF111113),
    card: Color(0xFF18181B),
    bubble: Color(0xFF232328),
    raised: Color(0xFF2D2D33),
    line: Color(0x14FFFFFF),
    text: Color(0xFFEDEDEF),
    quiet: Color(0xFF93939C),
    accent: Color(0xFFF0B44C),
  );

  static ThemeData of(ThemeData base) {
    final c = base.brightness == Brightness.dark ? _dark : _light;
    final scheme = base.colorScheme.copyWith(
      primary: c.accent,
      onPrimary: c.canvas,
      primaryContainer: c.bubble,
      onPrimaryContainer: c.text,
      secondaryContainer: c.bubble,
      onSecondaryContainer: c.text,
      surface: c.canvas,
      onSurface: c.text,
      onSurfaceVariant: c.quiet,
      surfaceContainerLowest: c.canvas,
      surfaceContainerLow: c.card,
      surfaceContainer: c.card,
      surfaceContainerHigh: c.card,
      surfaceContainerHighest: c.bubble,
      outline: c.raised,
      outlineVariant: c.line,
      surfaceTint: Colors.transparent,
    );
    final text = base.textTheme.apply(bodyColor: c.text, displayColor: c.text);
    return base.copyWith(
      colorScheme: scheme,
      scaffoldBackgroundColor: c.canvas,
      canvasColor: c.canvas,
      dividerColor: c.line,
      textTheme: text.copyWith(
        bodyMedium: text.bodyMedium?.copyWith(
          fontSize: 16,
          height: 1.45,
          letterSpacing: 0,
        ),
        bodyLarge: text.bodyLarge?.copyWith(letterSpacing: 0),
        bodySmall: text.bodySmall?.copyWith(letterSpacing: 0),
        titleLarge: text.titleLarge?.copyWith(
          fontWeight: FontWeight.w600,
          letterSpacing: -0.3,
        ),
        labelMedium: text.labelMedium?.copyWith(
          color: c.quiet,
          letterSpacing: 0,
        ),
        labelSmall: text.labelSmall?.copyWith(color: c.quiet, letterSpacing: 0),
      ),
      appBarTheme: AppBarTheme(
        backgroundColor: c.canvas,
        foregroundColor: c.text,
        elevation: 0,
        scrolledUnderElevation: 0,
        titleTextStyle: text.titleMedium?.copyWith(
          fontWeight: FontWeight.w600,
          letterSpacing: 0,
        ),
      ),
      cardTheme: CardThemeData(
        color: c.card,
        elevation: 0,
        margin: EdgeInsets.zero,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(14),
          side: BorderSide(color: c.line),
        ),
      ),
      floatingActionButtonTheme: FloatingActionButtonThemeData(
        backgroundColor: c.text,
        foregroundColor: c.canvas,
        elevation: 0,
        highlightElevation: 0,
        shape: const StadiumBorder(),
      ),
    );
  }

  @override
  Widget build(BuildContext context) =>
      Theme(data: of(Theme.of(context)), child: child);
}
