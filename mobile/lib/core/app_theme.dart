import 'package:flutter/material.dart';

/// What a color means. Amber is the App's accent and says that a person is
/// needed or that the Agent is at work; the others are states of a thing.
@immutable
class StatusColors extends ThemeExtension<StatusColors> {
  const StatusColors({
    required this.running,
    required this.success,
    required this.attention,
    required this.danger,
    required this.off,
  });
  final Color running;
  final Color success;
  final Color attention;
  final Color danger;
  final Color off;

  static const light = StatusColors(
    running: Color(0xFF0F766E),
    success: Color(0xFF3F7D20),
    attention: Color(0xFF8A5A00),
    danger: Color(0xFFB3261E),
    off: Color(0xFF8E8E96),
  );
  static const dark = StatusColors(
    running: Color(0xFF4FB8AE),
    success: Color(0xFF8CC56E),
    attention: Color(0xFFF0B44C),
    danger: Color(0xFFF2836F),
    off: Color(0xFF6E6E77),
  );

  static StatusColors of(BuildContext context) =>
      Theme.of(context).extension<StatusColors>() ??
      (Theme.of(context).brightness == Brightness.dark ? dark : light);

  @override
  StatusColors copyWith() => this;

  @override
  StatusColors lerp(StatusColors? other, double t) => other == null
      ? this
      : StatusColors(
          running: Color.lerp(running, other.running, t)!,
          success: Color.lerp(success, other.success, t)!,
          attention: Color.lerp(attention, other.attention, t)!,
          danger: Color.lerp(danger, other.danger, t)!,
          off: Color.lerp(off, other.off, t)!,
        );
}

extension AppText on TextTheme {
  /// The name of something inside a page.
  TextStyle? get heading => titleMedium?.copyWith(fontWeight: FontWeight.w600);
}

const _light = (
  canvas: Color(0xFFF6F6F7),
  card: Color(0xFFFFFFFF),
  bubble: Color(0xFFEAEAED),
  raised: Color(0xFFD9D9DE),
  line: Color(0x14000000),
  text: Color(0xFF18181B),
  quiet: Color(0xFF62626A),
  status: StatusColors.light,
);
const _dark = (
  canvas: Color(0xFF111113),
  card: Color(0xFF18181B),
  bubble: Color(0xFF232328),
  raised: Color(0xFF3A3A42),
  line: Color(0x14FFFFFF),
  text: Color(0xFFEDEDEF),
  quiet: Color(0xFF9A9AA3),
  status: StatusColors.dark,
);

/// The App's look: neutral surfaces that stay behind the content, rows in
/// rounded groups, one strong button to a page, and color only where it means
/// something (see [StatusColors]).
ThemeData appTheme(Brightness brightness) {
  final c = brightness == Brightness.dark ? _dark : _light;
  final base = ThemeData(colorSchemeSeed: Colors.amber, brightness: brightness);
  final scheme = base.colorScheme.copyWith(
    primary: c.status.attention,
    onPrimary: c.canvas,
    primaryContainer: c.bubble,
    onPrimaryContainer: c.text,
    secondary: c.text,
    onSecondary: c.canvas,
    secondaryContainer: c.bubble,
    onSecondaryContainer: c.text,
    tertiary: c.status.running,
    tertiaryContainer: c.bubble,
    onTertiaryContainer: c.text,
    error: c.status.danger,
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
  final plain = base.textTheme.apply(bodyColor: c.text, displayColor: c.text);
  TextStyle style(
    TextStyle? from,
    double size, {
    FontWeight weight = FontWeight.w400,
    double spacing = 0,
    double height = 1.4,
    Color? color,
  }) => from!.copyWith(
    fontSize: size,
    fontWeight: weight,
    letterSpacing: spacing,
    height: height,
    color: color,
  );
  final text = plain.copyWith(
    headlineSmall: style(
      plain.headlineSmall,
      24,
      weight: FontWeight.w600,
      spacing: -0.4,
      height: 1.25,
    ),
    titleLarge: style(
      plain.titleLarge,
      22,
      weight: FontWeight.w600,
      spacing: -0.3,
      height: 1.25,
    ),
    // What a dropdown shows its value in; see [AppText.heading] for titles.
    titleMedium: style(plain.titleMedium, 16, height: 1.35),
    titleSmall: style(plain.titleSmall, 14, weight: FontWeight.w600),
    bodyLarge: style(plain.bodyLarge, 16),
    bodyMedium: style(plain.bodyMedium, 15, height: 1.45),
    bodySmall: style(plain.bodySmall, 13),
    labelLarge: style(plain.labelLarge, 15, weight: FontWeight.w600),
    labelMedium: style(
      plain.labelMedium,
      13,
      weight: FontWeight.w500,
      color: c.quiet,
    ),
    labelSmall: style(
      plain.labelSmall,
      12,
      weight: FontWeight.w500,
      color: c.quiet,
    ),
  );
  OutlineInputBorder field(Color color) => OutlineInputBorder(
    borderRadius: BorderRadius.circular(12),
    borderSide: BorderSide(color: color),
  );
  const button = Size(48, 44);
  final shape = RoundedRectangleBorder(borderRadius: BorderRadius.circular(14));
  return base.copyWith(
    colorScheme: scheme,
    extensions: [c.status],
    scaffoldBackgroundColor: c.canvas,
    canvasColor: c.canvas,
    dividerColor: c.line,
    dividerTheme: DividerThemeData(color: c.line, space: 1, thickness: 1),
    textTheme: text,
    appBarTheme: AppBarTheme(
      backgroundColor: c.canvas,
      foregroundColor: c.text,
      elevation: 0,
      scrolledUnderElevation: 0,
      titleTextStyle: text.heading,
    ),
    cardTheme: CardThemeData(
      color: c.card,
      elevation: 0,
      margin: EdgeInsets.zero,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(16),
        side: BorderSide(color: c.line),
      ),
    ),
    listTileTheme: ListTileThemeData(
      contentPadding: const EdgeInsets.symmetric(horizontal: 16),
      titleTextStyle: text.bodyLarge,
      subtitleTextStyle: text.bodySmall?.copyWith(color: c.quiet),
      leadingAndTrailingTextStyle: text.bodySmall?.copyWith(color: c.quiet),
      iconColor: c.quiet,
    ),
    inputDecorationTheme: InputDecorationTheme(
      filled: true,
      fillColor: c.card,
      contentPadding: const EdgeInsets.symmetric(horizontal: 14, vertical: 14),
      border: field(c.line),
      enabledBorder: field(c.line),
      disabledBorder: field(c.line),
      focusedBorder: field(c.quiet),
      errorBorder: field(c.status.danger),
      focusedErrorBorder: field(c.status.danger),
      labelStyle: text.bodyMedium?.copyWith(color: c.quiet),
      floatingLabelStyle: text.bodyMedium?.copyWith(color: c.quiet),
      hintStyle: text.bodyMedium?.copyWith(color: c.quiet),
      helperStyle: text.bodySmall?.copyWith(color: c.quiet),
      errorStyle: text.bodySmall?.copyWith(color: c.status.danger),
      helperMaxLines: 4,
      errorMaxLines: 4,
    ),
    filledButtonTheme: FilledButtonThemeData(
      style: FilledButton.styleFrom(
        minimumSize: button,
        backgroundColor: c.text,
        foregroundColor: c.canvas,
        textStyle: text.labelLarge,
        shape: shape,
      ),
    ),
    outlinedButtonTheme: OutlinedButtonThemeData(
      style: OutlinedButton.styleFrom(
        minimumSize: button,
        backgroundColor: c.card,
        foregroundColor: c.text,
        side: BorderSide(color: c.line),
        textStyle: text.labelLarge,
        shape: shape,
      ),
    ),
    textButtonTheme: TextButtonThemeData(
      style: TextButton.styleFrom(
        minimumSize: button,
        foregroundColor: c.text,
        textStyle: text.labelLarge,
        shape: shape,
      ),
    ),
    segmentedButtonTheme: SegmentedButtonThemeData(
      style: SegmentedButton.styleFrom(
        backgroundColor: c.card,
        foregroundColor: c.quiet,
        selectedBackgroundColor: c.bubble,
        selectedForegroundColor: c.text,
        side: BorderSide(color: c.line),
        textStyle: text.labelLarge,
      ),
    ),
    switchTheme: SwitchThemeData(
      trackColor: WidgetStateProperty.resolveWith(
        (states) =>
            states.contains(WidgetState.selected) ? c.status.success : c.raised,
      ),
      thumbColor: WidgetStatePropertyAll(
        brightness == Brightness.dark ? c.text : Colors.white,
      ),
      trackOutlineColor: const WidgetStatePropertyAll(Colors.transparent),
    ),
    checkboxTheme: CheckboxThemeData(
      fillColor: WidgetStateProperty.resolveWith(
        (states) =>
            states.contains(WidgetState.selected) ? c.text : Colors.transparent,
      ),
      checkColor: WidgetStatePropertyAll(c.canvas),
      side: BorderSide(color: c.quiet, width: 1.5),
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(5)),
    ),
    chipTheme: ChipThemeData(
      backgroundColor: c.bubble,
      selectedColor: c.raised,
      checkmarkColor: c.text,
      side: BorderSide(color: c.line),
      labelStyle: text.bodySmall,
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(10)),
    ),
    dialogTheme: DialogThemeData(
      backgroundColor: c.card,
      elevation: 0,
      titleTextStyle: text.heading?.copyWith(fontSize: 18),
      contentTextStyle: text.bodyMedium,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(22),
        side: BorderSide(color: c.line),
      ),
    ),
    bottomSheetTheme: BottomSheetThemeData(
      backgroundColor: c.card,
      elevation: 0,
      shape: const RoundedRectangleBorder(
        borderRadius: BorderRadius.vertical(top: Radius.circular(22)),
      ),
    ),
    popupMenuTheme: PopupMenuThemeData(
      color: c.card,
      elevation: 0,
      textStyle: text.bodyMedium,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(14),
        side: BorderSide(color: c.raised),
      ),
    ),
    expansionTileTheme: ExpansionTileThemeData(
      shape: const Border(),
      collapsedShape: const Border(),
      iconColor: c.quiet,
      collapsedIconColor: c.quiet,
      textColor: c.text,
    ),
    snackBarTheme: SnackBarThemeData(
      behavior: SnackBarBehavior.floating,
      backgroundColor: c.text,
      contentTextStyle: text.bodyMedium?.copyWith(color: c.canvas),
      shape: shape,
    ),
    progressIndicatorTheme: ProgressIndicatorThemeData(
      color: c.status.attention,
      linearTrackColor: Colors.transparent,
      linearMinHeight: 2,
    ),
    navigationBarTheme: NavigationBarThemeData(
      backgroundColor: c.canvas,
      elevation: 0,
      height: 64,
      indicatorColor: c.bubble,
      labelTextStyle: WidgetStateProperty.resolveWith(
        (states) => text.labelSmall?.copyWith(
          color: states.contains(WidgetState.selected) ? c.text : c.quiet,
        ),
      ),
      iconTheme: WidgetStateProperty.resolveWith(
        (states) => IconThemeData(
          size: 24,
          color: states.contains(WidgetState.selected) ? c.text : c.quiet,
        ),
      ),
    ),
    floatingActionButtonTheme: FloatingActionButtonThemeData(
      backgroundColor: c.text,
      foregroundColor: c.canvas,
      elevation: 0,
      highlightElevation: 0,
      extendedTextStyle: text.labelLarge,
      shape: const StadiumBorder(),
    ),
  );
}
