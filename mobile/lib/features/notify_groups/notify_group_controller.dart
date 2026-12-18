import '../../core/butter_api.dart';
import '../../core/config_errors.dart';
import '../../core/config_resource_controller.dart';
import '../../core/notify_group_errors.dart';
import '../../gen/agents/v1/agent.pb.dart';
import '../../gen/agents/v1/bark.pb.dart';
import '../../gen/agents/v1/telegram.pb.dart';

class NotifyGroupController extends ConfigResourceController<NotifyGroup> {
  NotifyGroupController({
    required super.newApi,
    required super.token,
    required super.workspaceId,
    required super.onUnauthenticated,
  }) : super(kind: ConfigKind.notifyGroup);

  @override
  String idOf(NotifyGroup item) => item.name;

  @override
  Future<List<NotifyGroup>> readAll(ButterApi api) =>
      api.listNotifyGroups(token, workspaceId);

  @override
  Future<NotifyGroup> readOne(ButterApi api, String id) =>
      api.getNotifyGroup(token, workspaceId, id);

  @override
  Future<NotifyGroup> createOne(ButterApi api, NotifyGroup draft) =>
      api.createNotifyGroup(token, workspaceId, draft);

  @override
  Future<NotifyGroup> updateOne(ButterApi api, NotifyGroup draft) =>
      api.updateNotifyGroup(token, workspaceId, draft);

  @override
  Future<void> deleteOne(ButterApi api, String id) =>
      api.deleteNotifyGroup(token, workspaceId, id);

  @override
  String writeFailureMessage(
    Object failure,
    ConfigOperation operation,
    String scope,
  ) {
    final op = switch (operation) {
      ConfigOperation.create => NotifyGroupOperation.create,
      ConfigOperation.update => NotifyGroupOperation.update,
      ConfigOperation.delete => NotifyGroupOperation.delete,
      _ => NotifyGroupOperation.load,
    };
    return notifyGroupFailureMessage(failure, op);
  }

  List<TelegramDestination> telegramDestinations = const [];
  List<BarkDestination> barkDestinations = const [];
  ConfigLoad referenceState = ConfigLoad.idle;
  String? referenceError;
  int _referenceSeq = 0;

  Future<void> loadReferences() async {
    if (disposed) return;
    final epoch = this.epoch, seq = ++_referenceSeq;
    referenceState = ConfigLoad.loading;
    referenceError = null;
    emit();
    // Each list is read on its own and kept when it succeeds, so a failure of
    // one never discards the other. The first failure is what the page shows.
    Object? failed;
    try {
      final telegram = await api.listTelegramDestinations(token, workspaceId);
      if (!live(epoch) || seq != _referenceSeq) return;
      telegramDestinations = List.unmodifiable(telegram);
    } catch (failure) {
      if (!live(epoch) || seq != _referenceSeq) return;
      failed ??= failure;
    }
    try {
      final bark = await api.listBarkDestinations(token, workspaceId);
      if (!live(epoch) || seq != _referenceSeq) return;
      barkDestinations = List.unmodifiable(bark);
    } catch (failure) {
      if (!live(epoch) || seq != _referenceSeq) return;
      failed ??= failure;
    }
    if (failed == null) {
      referenceState = ConfigLoad.ready;
    } else if (expired(failed)) {
      return;
    } else {
      referenceState = ConfigLoad.failed;
      referenceError = notifyGroupFailureMessage(
        failed,
        NotifyGroupOperation.load,
      );
    }
    emit();
  }

  @override
  void onSuspend() {
    telegramDestinations = const [];
    barkDestinations = const [];
    referenceState = ConfigLoad.idle;
    referenceError = null;
  }

  @override
  Future<void> onRecover() async => loadReferences();

  Future<bool> toggleEnabled(NotifyGroup group, bool enabled) async =>
      update(group.deepCopy()..enabled = enabled);
}
