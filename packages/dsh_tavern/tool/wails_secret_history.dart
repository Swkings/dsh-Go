import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:archive/archive.dart';
import 'package:dsh_tavern/dsh_tavern.dart';

typedef _Json = Map<String, Object?>;

const _fact = 'private-registered-fact';
const _registry = {
  'v': 1,
  'slots': [
    {
      'id': 'private-identity',
      'path': '/private_fact',
      'entityPath': '/entity',
      'unbound': {'exists': true, 'value': null},
      'bindWhen': true,
      'release': {
        'id': 'private-release',
        'audience': 'currentCharacter',
        'when': {'var': 'revealed'},
        'template': 'private-template {{fact}}',
      },
    },
  ],
};

// Mirror t18_secret_release_test.dart. Only the model output is synthetic.
// A proposal is not a binding until a subsequent main reply commits.
class _Provider extends TavernModelClient {
  @override
  Stream<ModelDelta> generate({
    required TavernModelConfig config,
    required _Json body,
    required ModelCancellation cancellation,
    void Function(int attempt)? onRequestStarted,
  }) async* {
    final choice = body['tool_choice'];
    final function = choice is _Json ? choice['function'] : null;
    final tool = function is _Json ? function['name'] : null;
    if (tool != 'direct' && tool != 'propose_secrets') {
      yield ModelText('Dart reply');
      yield ModelFinished('stop');
      return;
    }
    yield ModelToolFragment(
      index: 0,
      id: 'proposal',
      type: 'function',
      name: tool as String,
      arguments: jsonEncode(
        tool == 'direct'
            ? {
                'notes': '',
                'beat': '',
                'prefetch': [],
                'suggestions': [
                  for (var i = 0; i < 3; i++) {'text': 'choice-$i', 'risk': ''},
                ],
                'events': [],
              }
            : {
                'notes': 'private-notes',
                'facts': [
                  {'slotId': 'private-identity', 'value': _fact},
                ],
              },
      ),
    );
    yield ModelFinished('tool_calls');
  }
}

Future<void> _capture(Directory root, File output, bool pack) async {
  final engine = await TavernEngine.openDirectory(
    root,
    config: TavernModelConfig(apiKey: () async => null, deepseek: true, thinking: false),
    modelClient: _Provider(),
  );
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
                      'entity': {'type': 'string'},
                      'private_fact': {
                        'type': ['string', 'null'],
                        'x-dsh-hidden': true,
                        'x-dsh-by': ['rules', 'user'],
                      },
                      'revealed': {'type': 'boolean'},
                    },
                  },
                  'init': {'entity': 'private-目标<&>', 'private_fact': null, 'revealed': false},
                },
                if (!pack) 'director': {'secretSlots': _registry},
              },
            },
          },
        }),
      ),
    );
    if (pack) {
      final manifest = {
        'formatVersion': 1,
        'packId': 'private-pack',
        'packVersion': 'one',
        'dshgo': {
          'v': 1,
          'director': {'secretSlots': _registry},
        },
      };
      final archive = Archive()..addFile(ArchiveFile.string('pack.json', jsonEncode(manifest)));
      final installed = await engine.importGameplayPack(Uint8List.fromList(ZipEncoder().encode(archive)));
      final target = TavernPackScopeTarget(kind: TavernGameplayScope.character, targetId: card.id);
      await engine.updateGameplayBindings(
        target,
        expected: (await engine.readGameplayBindings(target)).token,
        operationId: 'bind-policy',
        edits: [TavernPackBindingCreate(clientKey: 'policy', packRef: installed.ref)],
      );
    }
    final chat = await engine.createChat(card.id);
    await engine.setSettings({
      'director': {'enabled': true, 'secretsEnabled': true, 'every': 1},
    });
    for (var turn = 0; turn < 2; turn++) {
      final events = await engine.send(chat, '').toList();
      if (events.whereType<TavernTurnDone>().length != 1) throw StateError('Expected a completed reply.');
      await engine.watchDirector(chat).firstWhere((s) => s.pendingJobs == 0).timeout(const Duration(seconds: 10));
      final state = await engine.readState(chat);
      if ((state.values! as _Json)['private_fact'] != (turn == 0 ? null : _fact)) throw StateError('Binding mismatch.');
      await engine.setSettings({
        'director': {'every': 1000},
      });
    }
    final runs = await engine.readAgentRuns(chat, limit: 100);
    if (!runs.any((r) => r.kind == 'director.secret_bind' && r.result['committed'] == true)) {
      throw StateError('No committed binding.');
    }
    await output.writeAsBytes((await engine.exportChat(chat)).first.bytes);
  } finally {
    await engine.close();
  }
}

Future<void> main(List<String> args) async {
  for (final source in ['card', 'pack']) {
    await _capture(Directory('${args[0]}/$source'), File('${args[0]}/$source.jsonl'), source == 'pack');
  }
}
