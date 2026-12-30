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

Uint8List _pack({required bool mirror, bool dormant = false}) {
  const schema = {
    'type': 'object',
    'required': ['n'],
    'properties': {
      'n': {'type': 'integer', 'default': 1, 'description': 'private-schema-note'},
    },
  };
  final manifest = {
    'formatVersion': 1,
    'packId': dormant ? 'other' : 'count',
    'packVersion': dormant ? 'two' : 'one',
    if (mirror || dormant)
      'dshgo': {
        'v': 1,
        if (mirror) 'state': {'schema': schema},
        if (dormant)
          'story': {
            'acts': [
              {'id': 'dormant'},
            ],
          },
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
Future<Map<String, Object?>> _capture(
  Directory root,
  TavernGameplayScope kind, {
  bool reply = false,
  int? disabledAt,
}) async {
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
    final edits = [TavernPackBindingCreate(clientKey: 'count', packRef: pack.ref)];
    if (disabledAt != null) {
      final other = await engine.importGameplayPack(_pack(mirror: false, dormant: true));
      edits.insert(disabledAt, TavernPackBindingCreate(clientKey: 'other', packRef: other.ref, enabled: false));
    }
    await engine.updateGameplayBindings(
      scope,
      expected: (await engine.readGameplayBindings(scope)).token,
      operationId: 'bind',
      edits: edits,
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

Map<String, Object?> _rule(int step) => {
  'id': 'arrival',
  'when': true,
  'once': true,
  'do': [
    {
      'type': 'state',
      'ops': [
        {'op': 'add', 'path': '/score', 'value': step, 'why': 'arrival'},
      ],
    },
    {'type': 'notice', 'text': 'private-notice'},
  ],
};

Future<Map<String, Object?>> _mixed(Directory root) async {
  final engine = await TavernEngine.openDirectory(root);
  try {
    final card = await engine.importCard(
      utf8.encode(
        jsonEncode({
          'spec': 'chara_card_v3',
          'spec_version': '3.0',
          'data': {
            'name': 'Guide',
            'first_mes': 'Welcome',
            'extensions': {
              'dshgo': {
                'v': 1,
                'state': {
                  'schema': {
                    'type': 'object',
                    'properties': {
                      'n': {'type': 'integer', 'default': 1},
                      'score': {'type': 'integer', 'default': 0},
                    },
                  },
                  'rules': [_rule(1)],
                },
              },
            },
          },
        }),
      ),
    );
    Future<Uint8List> bind(TavernGameplayScope scope, int step, [String? id]) async {
      final name = scope.name;
      final manifest = {
        'formatVersion': 1,
        'packId': name,
        'packVersion': 'one',
        'dshgo': {
          'v': 1,
          'state': {
            'rules': [_rule(step)],
          },
        },
        if (scope == TavernGameplayScope.global)
          'schemaPatches': [
            {
              'path': '/route',
              'node': {'type': 'string', 'default': 'sea'},
            },
          ],
      };
      final zip = Archive()..addFile(ArchiveFile.string('pack.json', jsonEncode(manifest)));
      final bytes = Uint8List.fromList(ZipEncoder().encode(zip));
      final pack = await engine.importGameplayPack(bytes);
      final target = TavernPackScopeTarget(kind: scope, targetId: id);
      await engine.updateGameplayBindings(
        target,
        expected: (await engine.readGameplayBindings(target)).token,
        operationId: 'bind-$name',
        edits: [TavernPackBindingCreate(clientKey: name, packRef: pack.ref)],
      );
      return bytes;
    }

    final global = await bind(TavernGameplayScope.global, 2);
    await bind(TavernGameplayScope.character, 4, card.id);
    final chat = await engine.createChat(card.id);
    await bind(TavernGameplayScope.chat, 8, chat);
    final edit = await engine.setStateValue(chat, '/n', 7);
    if (!edit.applied) throw StateError('Expected a composed edit.');
    final file = (await engine.exportChat(chat)).first;
    final message = StChatDocument.decode(file.fileName, file.bytes).messages.last;
    final saved = ((message['extra'] as Map)['dshgo'] as Map)['tavernState'] as Map;
    return {'id': saved['dshgoPackDefinitionConfigId'], 'values': edit.snapshot.values, 'global': base64Encode(global)};
  } finally {
    await engine.close();
  }
}

Future<void> main(List<String> args) async {
  final captures = {
    for (final kind in TavernGameplayScope.values)
      kind.name: await _capture(Directory('${args[0]}/${kind.name}'), kind),
    'reply': await _capture(Directory('${args[0]}/reply'), TavernGameplayScope.character, reply: true),
    'disabledFirst': await _capture(
      Directory('${args[0]}/disabledFirst'),
      TavernGameplayScope.character,
      disabledAt: 0,
    ),
    'disabledLast': await _capture(Directory('${args[0]}/disabledLast'), TavernGameplayScope.character, disabledAt: 1),
    'mixed': await _mixed(Directory('${args[0]}/mixed')),
  };
  await File(args[1]).writeAsString(jsonEncode(captures));
}
