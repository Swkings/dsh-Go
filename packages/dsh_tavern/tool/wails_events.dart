import 'dart:convert';
import 'dart:io';

import 'package:dsh_tavern/dsh_tavern.dart';

typedef _Json = Map<String, Object?>;

// Only the provider is local. The engine admits the proposal, runs card
// handlers and persists branch checkpoints through its normal public APIs.
class _Provider extends TavernModelClient {
  int delivered = 0;

  @override
  Stream<ModelDelta> generate({
    required TavernModelConfig config,
    required _Json body,
    required ModelCancellation cancellation,
    void Function(int attempt)? onRequestStarted,
  }) async* {
    final tools = (body['tools'] as List<Object?>? ?? []).cast<_Json>();
    if (tools.any((tool) => (tool['function']! as _Json)['name'] == 'direct')) {
      yield ModelToolFragment(
        index: 0,
        id: 'plan',
        type: 'function',
        name: 'direct',
        arguments: jsonEncode({
          'notes': 'test',
          'beat': 'plan',
          'prefetch': [],
          'suggestions': [
            for (var i = 0; i < 3; i++) {'text': 'option $i', 'risk': ''},
          ],
          'events': [
            {'name': 'proposal', 'data': 'pending-event'},
          ],
        }),
      );
      yield ModelFinished('tool_calls');
      return;
    }
    for (final message in (body['messages']! as List<Object?>).cast<_Json>()) {
      delivered += 'next {{user}}'.allMatches(message['content']! as String).length;
    }
    yield ModelText('Dart reply');
    yield ModelFinished('stop');
  }
}

Future<_Json> _read(TavernEngine engine, String id) async {
  final events = (await engine.readDirector(id)).eventRules!;
  if (events['valid'] != true || events['executable'] != true || events['initialized'] != true) {
    throw StateError('Expected a valid persisted event ledger.');
  }
  return {
    'values': (await engine.readState(id)).values,
    for (final key in ['fingerprint', 'consumed', 'firedHandlers', 'pendingPrompts', 'pendingConsumed', 'effects'])
      key: events[key],
  };
}

Future<_Json> _turn(TavernEngine engine, String id) async {
  final run = await engine.runDirector(id);
  if (!run.success) throw StateError('Director failed: ${run.failure}');
  final events = await engine.send(id, '').toList();
  if (events.whereType<TavernTurnDone>().length != 1) throw StateError('Main turn failed.');
  return _read(engine, id);
}

Future<void> main(List<String> args) async {
  final provider = _Provider();
  final engine = await TavernEngine.openDirectory(
    Directory(args[0]),
    config: TavernModelConfig(apiKey: () async => null),
    modelClient: provider,
  );
  try {
    await engine.setSettings({
      'director': {'enabled': true, 'every': 1000},
    });
    final bytes = await File(args[1]).readAsBytes();
    final output = File(args[2]);
    if (args[1].endsWith('.json')) {
      final card = await engine.importCard(bytes);
      final id = await engine.createChat(card.id);
      await output.writeAsString(jsonEncode({'seed': await _turn(engine, id)}));
    } else {
      final source = (await engine.watchChats().first).single;
      final imported = await engine.importChats(source.characterId, [
        TavernChatFile(fileName: 'go.jsonl', bytes: bytes),
      ]);
      final id = imported.chatIds.single;
      if ((await engine.readDirector(id)).latestSuccess != null) throw StateError('Unexpected imported plan.');
      final selected = await _read(engine, id);
      final leaf = (await engine.path(id)).last.nodeId;
      final original = (await engine.tree(id)).singleWhere((node) => node.preview == 'Dart reply');
      await engine.selectNode(id, original.nodeId);
      final sibling = await _read(engine, id);
      await engine.selectNode(id, leaf);
      final continued = await _turn(engine, id);
      await output.writeAsString(
        jsonEncode({'selected': selected, 'sibling': sibling, 'continued': continued, 'delivered': provider.delivered}),
      );
    }
  } finally {
    await engine.close();
  }
}
