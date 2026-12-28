import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:archive/archive.dart';
import 'package:dsh_tavern/dsh_tavern.dart';

const _scope = TavernPackScopeTarget(kind: TavernGameplayScope.global);

Uint8List _pack(int version) {
  final manifest = {
    'formatVersion': 1,
    'packId': 'islands',
    'packVersion': '\uFEFF$version',
    'resources': [
      {
        'localId': '\uFEFFbook',
        'kind': 'lorebook',
        'path': 'book.json',
        'entries': [
          {'localId': 'main', 'pointer': '/entries/a~1b~0'},
          {'localId': 'empty', 'pointer': '/entries/empty'},
          if (version == 2) {'localId': 'later', 'pointer': '/entries/later'},
        ],
      },
    ],
  };
  final book = {
    'entries': {
      'a/b~': {
        'uid': 7,
        'key': ['ship'],
        'content': 'At sea',
        'sticky': version == 3 ? 3 : 2,
        'cooldown': 4,
        'delay': version == 1 ? 1 : null,
      },
      'empty': {'uid': 8, 'key': [], 'content': 'No timer'},
      if (version == 2) 'later': {'uid': 9, 'key': [], 'content': 'New port', 'cooldown': null},
    },
  };
  final archive = Archive()
    ..addFile(ArchiveFile.string('pack.json', jsonEncode(manifest)))
    ..addFile(ArchiveFile.string('book.json', jsonEncode(book)));
  return Uint8List.fromList(ZipEncoder().encode(archive));
}

Future<Map<String, Object?>> _seed(TavernEngine engine) async {
  final first = await engine.importGameplayPack(_pack(1));
  await engine.importGameplayPack(_pack(2));
  await engine.importGameplayPack(_pack(3));
  final initial = await engine.readGameplayBindings(_scope);
  final created = await engine.updateGameplayBindings(
    _scope,
    expected: initial.token,
    operationId: 'dart-create',
    edits: [TavernPackBindingCreate(clientKey: '\uFEFFcrew', packRef: first.ref)],
  );
  return {'committed': created.toJson()};
}

Future<Map<String, Object?>> _resume(TavernEngine engine) async {
  final current = await engine.readGameplayBindings(_scope);
  final primary = current.bindings.first;
  final secondary = current.bindings.last;
  final replay = await engine.updateGameplayBindings(
    _scope,
    expected: TavernGameplayRevision(domainId: current.token.domainId, revision: 1),
    operationId: 'go-upgrade',
    edits: [
      TavernPackBindingSelectVersion(bindingId: primary.bindingId, packVersion: '\uFEFF2'),
      TavernPackBindingCreate(clientKey: 'second', packRef: secondary.packRef, enabled: false),
    ],
  );
  if (replay.snapshot.scope.targetId != null) throw StateError('The global scope cannot have a target.');

  final select = TavernPackBindingSelectVersion(bindingId: primary.bindingId, packVersion: '\uFEFF3');
  try {
    await engine.updateGameplayBindings(_scope, expected: current.token, operationId: 'dart-reset', edits: [select]);
    throw StateError('Changed timer policy was accepted without a reset.');
  } on TavernGameplayException catch (error) {
    if (error.code != 'timer_policy_conflict') rethrow;
  }
  final reset = await engine.updateGameplayBindings(
    _scope,
    expected: current.token,
    operationId: 'dart-reset',
    edits: [
      select,
      TavernPackBindingResetOnce(bindingId: primary.bindingId),
      TavernPackBindingReorder(bindingIds: [secondary.bindingId, primary.bindingId]),
    ],
  );
  return {'before': current.toJson(), 'replayed': replay.toJson(), 'committed': reset.toJson()};
}

Future<void> main(List<String> args) async {
  final engine = await TavernEngine.openDirectory(Directory(args[1]));
  try {
    final result = switch (args[0]) {
      'seed' => await _seed(engine),
      'resume' => await _resume(engine),
      _ => throw ArgumentError('Expected seed or resume.'),
    };
    await File(args[2]).writeAsString(jsonEncode(result));
  } finally {
    await engine.close();
  }
}
