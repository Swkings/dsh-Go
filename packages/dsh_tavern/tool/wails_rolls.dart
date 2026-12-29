import 'dart:convert';
import 'dart:io';

import 'package:dsh_tavern/dsh_tavern.dart';

typedef _Json = Map<String, Object?>;

// Preserve spelling, duplicate fields and invalid documents through the
// original accumulator. Only the provider and the random source are local.
const _arguments = [
  '{"dice":"3d6-1","target":5,"label":" swim "}',
  '{"dice":"d2-0"}',
  '{"dice":"d8+1","label":"","target":6.0}',
  '{"dice":"1d20","label":null}',
  '{"dice":"1d20","target":null}',
  '{"dice":"d6","skill":"arcana"}',
  '{"dice":"d6+01"}',
  '{"dice":"d1"}',
  '{"dice":"d6","target":0.1}',
  '{"dice":"d6","target":1e400}',
  '{"dice":"d6","dice":"d8"}',
  'null',
  '{',
  '{"dice":"d4","label":"🔑"}',
];

class _Provider extends TavernModelClient {
  int requests = 0;
  late Object? tools;
  final receipts = <_Json>[];

  @override
  Stream<ModelDelta> generate({
    required TavernModelConfig config,
    required _Json body,
    required ModelCancellation cancellation,
    void Function(int attempt)? onRequestStarted,
  }) async* {
    if (++requests == 1) {
      tools = body['tools'];
      final calls = <_Json>[];
      for (final (i, raw) in _arguments.indexed) {
        final id = 'probe-$i';
        yield ModelToolFragment(index: i, id: id, type: 'function', name: 'roll', arguments: raw);
        calls.add({
          'id': id,
          'type': 'function',
          'function': {'name': 'roll', 'arguments': raw},
        });
      }
      yield ModelFinished(
        'tool_calls',
        assistantSnapshot: ModelAssistantSnapshot.fromCustomMessage({
          'role': 'assistant',
          'content': null,
          'tool_calls': calls,
        }),
      );
      return;
    }
    for (final row in (body['messages']! as List<Object?>).cast<_Json>()) {
      if (row['role'] != 'tool') continue;
      if (row['tool_call_id'] != 'probe-${receipts.length}') throw StateError('Unexpected call order.');
      receipts.add(jsonDecode(row['content']! as String) as _Json);
    }
    yield ModelText('Complete.');
    yield ModelFinished('stop');
  }
}

Future<void> main(List<String> args) async {
  final root = Directory(args.single);
  final provider = _Provider();
  var draws = 0;
  final engine = await TavernEngine.openDirectory(
    root,
    config: TavernModelConfig(apiKey: () async => null, deepseek: true, thinking: false),
    modelClient: provider,
    rollRandom: (max) => draws++ % max,
  );
  try {
    final card = await engine.importCard(utf8.encode('{"name":"Guide","first_mes":"Hello"}'));
    final chat = await engine.createChat(card.id);
    final events = await engine.send(chat, 'Check.').toList();
    if (events.whereType<TavernTurnDone>().length != 1 ||
        provider.requests != 2 ||
        provider.receipts.length != _arguments.length) {
      throw StateError('Expected one complete reply and a full roll exchange.');
    }
    for (final (i, wire) in provider.receipts.indexed) {
      final receipt = await engine.readToolReceipt(wire['executionId']! as String);
      if (receipt?.rawArguments != _arguments[i] || jsonEncode(receipt?.wireResult) != jsonEncode(wire)) {
        throw StateError('Persisted receipt differs from the transmitted roll.');
      }
    }
    await File('${root.path}/rolls.json').writeAsString(
      jsonEncode({'tools': provider.tools, 'arguments': _arguments, 'receipts': provider.receipts, 'draws': draws}),
    );
  } finally {
    await engine.close();
  }
}
