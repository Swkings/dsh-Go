import 'dart:convert';
import 'dart:io';

import 'package:dsh_client/dsh_client.dart';

// stdin and stdout are private pipes to the Go test. Never echo the launch
// credential or an exception that could contain a request URL.
Future<void> main() async {
  final options = jsonDecode(await utf8.decoder.bind(stdin).join()) as Map<String, dynamic>;
  final client = await DshClient.connect(baseUri: Uri.parse(options['base']), token: options['secret']);
  var step = 'create';
  try {
    final previous = options['sessionId'] as String?;
    final id = previous ?? (await client.createSession()).sessionId;
    if (options['decision'] != null) {
      step = 'verify approval';
      await verifyApproval(client, id, options['decision']);
      stdout.write(jsonEncode({'sessionId': id}));
      return;
    }
    final snapshot = await client.watch(id).firstWhere((event) => event is SessionSnapshotEvent);
    if (previous == null) {
      step = 'upload';
      final file = await client.uploadFile(id, [1, 2, 3, 4], name: '来自旧端.txt');
      step = 'prompt';
      final request = await client.prompt(id, '海港 Dart', fileReceiptIds: [file.receiptId]);
      step = 'rename';
      await client.renameSession(id, '旧端建会话');
      stdout.write(jsonEncode({'sessionId': id, 'requestId': request}));
    } else {
      step = 'read title';
      final row = (await client.listSessions()).singleWhere((s) => s.sessionId == id);
      if (row.title != 'Go 重新命名') throw StateError(step);
      step = 'read transcript';
      final view = ChatTranscript()..apply(snapshot);
      final messages = view.items.whereType<UserChatItem>().toList();
      final reply = messages.singleWhere((m) => m.requestId == options['requestId']);
      if (messages.length != 2 ||
          reply.files.single.bytes != 5 ||
          reply.files.single.name != '来自新端.txt' ||
          reply.text != '海港 Go')
        throw StateError(step);
      step = 'rename back';
      await client.renameSession(id, '旧端确认');
      stdout.write(jsonEncode({'sessionId': id}));
    }
  } catch (_) {
    stdout.write(jsonEncode({'step': step}));
    exitCode = 1;
  } finally {
    await client.close();
  }
}

// A pending request can arrive before its durable snapshot. Wait for both
// before replying so that the audit decision must be a new event.
Future<void> verifyApproval(DshClient client, String id, String decision) async {
  ApprovalRequest? pending;
  ApprovalAskedEvent? asked;
  await for (final event in client.watch(id)) {
    if (event is SessionSnapshotEvent) {
      asked = event.events.whereType<ApprovalAskedEvent>().single;
      if (asked.toolName != 'interop' || asked.callId != 'check-1') throw StateError('wrong tool');
      if (decision == 'allowed-once') {
        final result = event.events.whereType<ApprovalDecidedEvent>().single;
        if (result.approvalId != asked.approvalId || result.outcome != ApprovalOutcome.allowedOnce) {
          throw StateError('missing Go decision');
        }
        return;
      }
    } else if (event is ApprovalRequestedEvent) {
      pending = event.request;
    } else if (event is ApprovalDecidedEvent) {
      if (event.approvalId != asked?.approvalId || event.outcome != ApprovalOutcome.rejected) {
        throw StateError('wrong decision');
      }
      return;
    }
    if (decision == 'rejected' && asked != null && pending != null) {
      if (pending.toolName != asked.toolName || pending.callId != asked.callId || pending.sessionId != id) {
        throw StateError('wrong request');
      }
      await client.respondApproval(pending, ApprovalDecision.reject);
      pending = null;
    }
  }
  throw StateError('no decision');
}
