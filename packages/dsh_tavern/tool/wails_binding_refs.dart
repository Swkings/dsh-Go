import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:archive/archive.dart';
import 'package:dsh_tavern/dsh_tavern.dart';

const _scope = TavernPackScopeTarget(kind: TavernGameplayScope.global);

Uint8List _pack(String version) {
  final manifest = {
    'formatVersion': 1,
    'packId': 'fleet',
    'packVersion': version,
    'dshgo': {
      'v': 1,
      'cast': [
        {
          'id': 'card',
          'card': {'name': 'Captain $version'},
        },
      ],
    },
    'resources': [
      {'localId': 'marker', 'kind': 'asset', 'path': 'marker.bin'},
    ],
  };
  final archive = Archive()
    ..addFile(ArchiveFile.string('pack.json', jsonEncode(manifest)))
    ..addFile(ArchiveFile.bytes('marker.bin', [1, 2, 3]));
  return Uint8List.fromList(ZipEncoder().encode(archive));
}

Future<Map<String, Object?>> _seed(TavernEngine engine) async {
  final first = await engine.importGameplayPack(_pack('one'));
  await engine.importGameplayPack(_pack('two'));
  final imported = await engine.importDshgoCastMember(
    TavernCastSource.pack(packRef: first.ref),
    'card',
    operationId: 'dart-card',
  );
  final mapping = imported.mapping!;
  final ref = TavernCastImportRef(domainId: mapping.domainId, operationId: mapping.operationId);
  final initial = await engine.readGameplayBindings(_scope);
  final target = await engine.updateGameplayBindings(
    _scope,
    expected: initial.token,
    operationId: 'dart-target',
    edits: [TavernPackBindingCreate(clientKey: 'target', packRef: first.ref)],
  );
  final created = await engine.updateGameplayBindings(
    _scope,
    expected: target.snapshot.token,
    operationId: 'dart-create',
    edits: [
      TavernPackBindingCreate(
        clientKey: 'local',
        packRef: first.ref,
        aliases: {'\uFEFFfriend': target.createdBindings['target']!},
        castImports: {'card': ref},
      ),
    ],
  );
  return {'committed': created.toJson()};
}

Future<Map<String, Object?>> _resume(TavernEngine engine) async {
  final current = await engine.readGameplayBindings(_scope);
  final domain = current.token.domainId;
  final id = current.bindings.last.bindingId;
  final target = current.bindings.first.bindingId;
  final go = TavernCastImportRef(domainId: domain, operationId: 'go-card');
  final set = TavernPackBindingSetCastImports(bindingId: id, imports: {'card': go});
  final replay = await engine.updateGameplayBindings(
    _scope,
    expected: TavernGameplayRevision(domainId: domain, revision: 2),
    operationId: 'go-upgrade',
    edits: [
      TavernPackBindingSelectVersion(bindingId: id, packVersion: 'two'),
      TavernPackBindingSetAliases(bindingId: id, aliases: {'go': target}),
      set,
    ],
  );
  // A Go binding receipt does not establish a Dart character import.
  try {
    await engine.updateGameplayBindings(_scope, expected: current.token, operationId: 'reject-go', edits: [set]);
    throw StateError('Accepted a foreign cast import.');
  } on TavernGameplayException catch (error) {
    if (error.code != 'cast_import_not_found') rethrow;
  }
  final local = TavernCastImportRef(domainId: domain, operationId: 'dart-card');
  final changed = await engine.updateGameplayBindings(
    _scope,
    expected: current.token,
    operationId: 'dart-replace',
    edits: [
      TavernPackBindingSetAliases(bindingId: id, aliases: {'dart': target}),
      TavernPackBindingSetCastImports(bindingId: id, imports: {'card': local}),
    ],
  );
  return {'before': current.toJson(), 'replayed': replay.toJson(), 'committed': changed.toJson()};
}

Future<Map<String, Object?>> _clear(TavernEngine engine) async {
  final current = await engine.readGameplayBindings(_scope);
  final id = current.bindings.last.bindingId;
  final replay = await engine.updateGameplayBindings(
    _scope,
    expected: TavernGameplayRevision(domainId: current.token.domainId, revision: 4),
    operationId: 'go-clear',
    edits: [
      TavernPackBindingSetAliases(bindingId: id, aliases: const {}),
      TavernPackBindingSetCastImports(bindingId: id, imports: const {}),
    ],
  );
  return {'before': current.toJson(), 'replayed': replay.toJson()};
}

Future<void> main(List<String> args) async {
  final engine = await TavernEngine.openDirectory(Directory(args[1]));
  try {
    final result = switch (args[0]) {
      'seed' => await _seed(engine),
      'resume' => await _resume(engine),
      'clear' => await _clear(engine),
      _ => throw ArgumentError('Expected seed, resume, or clear.'),
    };
    await File(args[2]).writeAsString(jsonEncode(result));
  } finally {
    await engine.close();
  }
}
