import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:archive/archive.dart';
import 'package:dsh_tavern/dsh_tavern.dart';

class _Provider extends TavernModelClient {
  @override
  Stream<ModelDelta> generate({
    required TavernModelConfig config,
    required Map<String, Object?> body,
    required ModelCancellation cancellation,
    void Function(int attempt)? onRequestStarted,
  }) async* {
    yield ModelText('Reply');
    yield ModelFinished('stop');
  }
}

Uint8List _pack({required bool mirror}) {
  const schema = {
    'type': 'object',
    'required': ['n'],
    'properties': {
      'n': {'type': 'integer', 'default': 1, 'description': 'private-schema-note'},
    },
  };
  final manifest = {
    'formatVersion': 1,
    'packId': 'count',
    'packVersion': 'one',
    if (mirror)
      'dshgo': {
        'v': 1,
        'state': {'schema': schema},
      },
    'schemaPatches': [
      {'path': '', 'node': schema},
    ],
  };
  final archive = Archive()..addFile(ArchiveFile.string('pack.json', jsonEncode(manifest)));
  return Uint8List.fromList(ZipEncoder().encode(archive));
}

// Creating the chat records a null chat ID. Editing the physical greeting
// captures the real chat and produces an independently verifiable adoption.
Future<Map<String, Object?>> _capture(Directory root, TavernGameplayScope kind, {bool reply = false}) async {
  final engine = await TavernEngine.openDirectory(
    root,
    config: TavernModelConfig(apiKey: () async => null),
    modelClient: _Provider(),
  );
  try {
    final card = await engine.importCard(
      utf8.encode('{"spec":"chara_card_v3","spec_version":"3.0","data":{"name":"Guide","first_mes":"Welcome"}}'),
    );
    final pack = await engine.importGameplayPack(_pack(mirror: kind == TavernGameplayScope.global));
    final existing = kind == TavernGameplayScope.chat ? await engine.createChat(card.id) : null;
    final scope = TavernPackScopeTarget(
      kind: kind,
      targetId: kind == TavernGameplayScope.character ? card.id : existing,
    );
    await engine.updateGameplayBindings(
      scope,
      expected: (await engine.readGameplayBindings(scope)).token,
      operationId: 'bind',
      edits: [TavernPackBindingCreate(clientKey: 'count', packRef: pack.ref)],
    );
    final chat = existing ?? await engine.createChat(card.id);
    if (!(await engine.setStateValue(chat, '/n', 7)).applied) throw StateError('State edit failed.');
    if (reply) {
      final events = await engine.send(chat, '').toList();
      if (events.whereType<TavernTurnDone>().isEmpty) throw StateError('Expected a completed turn.');
    }
    final state = await engine.readState(chat);
    final file = (await engine.exportChat(chat)).first;
    final message = StChatDocument.decode(file.fileName, file.bytes).messages.last;
    final dshgo = (message['extra'] as Map)['dshgo'] as Map;
    final saved = dshgo['tavernState'] as Map;
    return {'id': saved['dshgoPackDefinitionConfigId'], 'values': state.values, 'inspection': dshgo['inspection']};
  } finally {
    await engine.close();
  }
}

Future<void> main(List<String> args) async {
  final captures = {
    for (final kind in TavernGameplayScope.values)
      kind.name: await _capture(Directory('${args[0]}/${kind.name}'), kind),
    'reply': await _capture(Directory('${args[0]}/reply'), TavernGameplayScope.character, reply: true),
  };
  await File(args[1]).writeAsString(jsonEncode(captures));
}
