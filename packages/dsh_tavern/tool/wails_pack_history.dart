import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:archive/archive.dart';
import 'package:dsh_tavern/dsh_tavern.dart';

class _Provider extends TavernModelClient {
  int turn = 0;

  @override
  Stream<ModelDelta> generate({
    required TavernModelConfig config,
    required Map<String, Object?> body,
    required ModelCancellation cancellation,
    void Function(int attempt)? onRequestStarted,
  }) async* {
    yield ModelText('Reply ${++turn}');
    yield ModelFinished('stop');
  }
}

Uint8List _pack(String version) {
  final manifest = {
    'formatVersion': 1,
    'packId': 'voyage',
    'packVersion': version,
    'dshgo': {
      'v': 1,
      'story': {
        'outline': 'private-outline-$version',
        'tension': [1.0],
        'acts': [
          {'id': version, 'title': 'Chapter $version'},
        ],
      },
    },
    'resources': [
      {
        'kind': 'lorebook',
        'localId': 'world',
        'path': 'world.json',
        'entries': [
          {'localId': 'island', 'pointer': '/entries/a~1b~0'},
        ],
      },
    ],
  };
  final book = {
    'entries': {
      'a/b~': {
        'uid': 'a/b~',
        'key': ['unused'],
        'content': 'private-lore',
      },
    },
  };
  final archive = Archive()
    ..addFile(ArchiveFile.string('pack.json', jsonEncode(manifest)))
    ..addFile(ArchiveFile.string('world.json', jsonEncode(book)));
  return Uint8List.fromList(ZipEncoder().encode(archive));
}

Future<Map<String, Object?>> _story(TavernEngine engine, String chat) async {
  final story = (await engine.readDirector(chat)).story!;
  if (story['valid'] != true || story['actTurns'] != 1 || story['effectiveConfigId'] is! String) {
    throw StateError('Expected an adopted stateless story.');
  }
  return {
    for (final key in ['effectiveConfigId', 'currentActId', 'fingerprint']) key: story[key],
  };
}

// Selecting the original leaf after the upgrade leaves the current binding
// deliberately different from that leaf's adopted story.
Future<void> main(List<String> args) async {
  final engine = await TavernEngine.openDirectory(
    Directory(args[0]),
    config: TavernModelConfig(apiKey: () async => null),
    modelClient: _Provider(),
  );
  try {
    await engine.setSettings({
      'director': {'enabled': true, 'every': 1000},
    });
    final card = await engine.importCard(
      utf8.encode('{"spec":"chara_card_v3","spec_version":"3.0","data":{"name":"Guide","first_mes":"Welcome"}}'),
    );
    final one = await engine.importGameplayPack(_pack('dock'));
    final two = await engine.importGameplayPack(_pack('sea'));
    final scope = TavernPackScopeTarget(kind: TavernGameplayScope.character, targetId: card.id);
    final created = await engine.updateGameplayBindings(
      scope,
      expected: (await engine.readGameplayBindings(scope)).token,
      operationId: 'bind',
      edits: [TavernPackBindingCreate(clientKey: 'voyage', packRef: one.ref)],
    );
    final chat = await engine.createChat(card.id);
    final greeting = (await engine.path(chat)).single.nodeId;
    if (!(await engine.setStateValue(chat, '/local', 7)).applied) throw StateError('Local edit failed.');
    await engine.send(chat, '').drain<void>();
    final first = (await engine.path(chat)).last.nodeId;
    await engine.selectNode(chat, greeting);
    await engine.updateGameplayBindings(
      scope,
      expected: created.snapshot.token,
      operationId: 'upgrade',
      edits: [
        TavernPackBindingSelectVersion(bindingId: created.createdBindings['voyage']!, packVersion: two.ref.packVersion),
      ],
    );
    await engine.send(chat, '').drain<void>();
    final sibling = await _story(engine, chat);
    await engine.selectNode(chat, first);
    await File(args[1]).writeAsString(jsonEncode([await _story(engine, chat), sibling]));
  } finally {
    await engine.close();
  }
}
