import 'package:flutter/scheduler.dart';
import 'package:flutter/widgets.dart';

/// Rebuilds a page whenever one of [watched] changes. A page that opens starts
/// to load while it is being built, and pages below it may watch the same
/// controller: those wait for the end of the frame, since nothing can be marked
/// for a rebuild during one.
mixin RebuildOn<T extends StatefulWidget> on State<T> {
  /// Read once, when the page opens.
  Iterable<Listenable?> get watched;

  late final _merged = Listenable.merge(watched);

  @override
  void initState() {
    super.initState();
    _merged.addListener(_rebuild);
  }

  @override
  void dispose() {
    _merged.removeListener(_rebuild);
    super.dispose();
  }

  void _rebuild() {
    if (!mounted) return;
    final binding = SchedulerBinding.instance;
    if (binding.schedulerPhase == SchedulerPhase.persistentCallbacks) {
      binding.addPostFrameCallback((_) {
        if (mounted) setState(() {});
      });
    } else {
      setState(() {});
    }
  }
}
