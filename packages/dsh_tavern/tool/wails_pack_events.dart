import 'dart:convert';
import 'dart:io';

import 'package:dsh_tavern/dsh_tavern.dart';

typedef _Json = Map<String, Object?>;

// Only the provider is local. Use wire names from the admitted capability,
// keeping a literal card proposal before both bindings in the same batch.
class _Provider extends TavernModelClient {
  late List<_Json> targets;
  int delivered = 0;

  @override
  Stream<ModelDelta> generate({
    required TavernModelConfig config,
    required _Json body,
    required ModelCancellation cancellation,
    void Function(int attempt)? onRequestStarted,
  }) async* {
    final tools = (body['tools'] as List<Object?>? ?? []).cast<_Json>();
    final messages = (body['messages']! as List<Object?>).cast<_Json>();
    if (tools.any((tool) => (tool['function']! as _Json)['name'] == 'direct')) {
      final input = jsonDecode(messages.last['content']! as String) as _Json;
      final capability = input['eventCapability']! as _Json;
      targets = (capability['eventMap']! as List<Object?>).cast<_Json>();
      final packs = targets.where((target) => (target['source']! as _Json)['kind'] == 'pack').toList();
      if (packs.isEmpty) throw StateError('Expected admitted pack targets.');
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
            {'name': packs.first['name'], 'data': 'raw'},
            for (final target in packs.reversed) {'name': target['wireName'], 'data': 'bound'},
            {'name': packs.first['wireName'], 'data': 'again'},
          ],
        }),
      );
      yield ModelFinished('tool_calls');
      return;
    }
    delivered = 'next {{user}}'.allMatches(jsonEncode(messages)).length;
    yield ModelText('Dart reply');
    yield ModelFinished('stop');
  }
}

Future<_Json> _turn(TavernEngine engine, _Provider provider, String chat) async {
  final run = await engine.runDirector(chat);
  if (!run.success) throw StateError('Expected a committed plan.');
  final events = await engine.send(chat, '').toList();
  if (events.whereType<TavernTurnDone>().length != 1) throw StateError('Expected a completed reply.');
  final file = (await engine.exportChat(chat)).first;
  final message = StChatDocument.decode(file.fileName, file.bytes).messages.last;
  final audit = (message['extra']! as _Json)['dshgo']! as _Json;
  final saved = audit['tavernState']! as _Json;
  return {
    'runId': run.id,
    'targets': provider.targets,
    'events': run.events,
    'invocation': (audit['directorEventInvocation']! as _Json)['id'],
    'effects': audit['directorEventEffects'],
    'delivered': provider.delivered,
    'consumed': audit['directorEventPackPendingConsumed'],
    'hostConsumed': audit['directorEventPendingConsumed'],
    'hostLedger': saved['dshgoDirectorEventRuntime'],
    'ledger': saved['dshgoPackRuntime'],
    'value': (saved['messageVariables'] as _Json?)?['dshgo'],
    'runtime': saved['dshgoStateRuntime'],
    'stateEffects': audit['stateEffects'],
    'story': saved['dshgoStoryRuntime'],
    'storyEffects': audit['storyEffects'],
  };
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
    final card = await engine.importCard(
      args.length == 4 && args[3].endsWith('.json')
          ? await File(args[3]).readAsBytes()
          : utf8.encode('{"spec":"chara_card_v3","spec_version":"3.0","data":{"name":"Guide","first_mes":"Welcome"}}'),
    );
    final pack = await engine.importGameplayPack(await File(args[1]).readAsBytes());
    final story = args.length == 4 && args[3].endsWith('.dshpack')
        ? await engine.importGameplayPack(await File(args[3]).readAsBytes())
        : null;
    const scope = TavernPackScopeTarget(kind: TavernGameplayScope.global);
    final receipt = await engine.updateGameplayBindings(
      scope,
      expected: (await engine.readGameplayBindings(scope)).token,
      operationId: 'bind',
      edits: [
        for (final key in ['a', if (args.length != 4 || args[3] != 'native') 'b'])
          TavernPackBindingCreate(clientKey: key, packRef: pack.ref),
        if (story != null) TavernPackBindingCreate(clientKey: 'story', packRef: story.ref),
      ],
    );
    final chat = await engine.createChat(card.id);
    await File(args[2]).writeAsString(
      jsonEncode({
        'snapshot': receipt.snapshot.toJson(),
        'turns': [await _turn(engine, provider, chat), await _turn(engine, provider, chat)],
      }),
    );
  } finally {
    await engine.close();
  }
}
