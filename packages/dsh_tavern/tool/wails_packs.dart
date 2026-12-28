import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:archive/archive.dart';
import 'package:dsh_tavern/dsh_tavern.dart';
import 'package:dsh_tavern/src/io/gameplay_pack_codec.dart' show gameplayPackResources;

final _at = DateTime.utc(2026, 11, 14);

Uint8List _pack(int version) {
  final manifest = {
    'formatVersion': 1,
    'packId': '\uFEFF群岛',
    'packVersion': '\uFEFF$version',
    'name': 'Harbour',
    'resources': [
      {
        'localId': '\uFEFFrules',
        'kind': 'regex',
        'path': 'rules.json',
        'entries': [
          {'localId': 'invalid', 'pointer': '/1'},
        ],
      },
      {'localId': 'cast', 'kind': 'castCard', 'path': 'cast.json'},
      {'localId': 'asset', 'kind': 'asset', 'path': '资源/𐀀.bin'},
    ],
    'foreign': [9007199254740993, null],
  };
  final text = const JsonEncoder.withIndent('  ').convert(manifest).replaceAll('\n', '\r\n');
  final archive = Archive()
    ..addFile(ArchiveFile.string('pack.json', '\uFEFF$text\r\n'))
    ..addFile(ArchiveFile.string('rules.json', '\uFEFF[42,{"findRegex":false,"replaceString":""}]'))
    ..addFile(
      ArchiveFile.string('cast.json', '\uFEFF{"spec":"chara_card_v3","spec_version":"3.0","data":{"name":"Keeper"}}'),
    )
    ..addFile(ArchiveFile.bytes('资源/𐀀.bin', [version, 0, 255]))
    ..addFile(ArchiveFile.bytes('unlisted.bin', [254, 1]));
  return Uint8List.fromList(ZipEncoder().encode(archive, modified: _at));
}

Future<Map<String, Object?>> _snapshot(TavernEngine engine, TavernPackVersion version) async {
  final resources = <String, String>{};
  for (final row in gameplayPackResources(version.manifest)) {
    final id = row['localId']! as String;
    final resource = await engine.readGameplayPackResource(version.ref, id);
    resources[id] = base64Encode(resource!.bytes);
  }
  return {
    'ref': version.ref.toJson(),
    'externalPackId': version.externalPackId,
    'availability': version.availability.toJson(),
    'removed': version.removed,
    'digest': version.digest,
    'manifestRaw': version.manifestRaw,
    'inspection': version.inspection,
    'archive': base64Encode(await engine.exportInstalledGameplayPack(version.ref)),
    'resources': resources,
  };
}

// The caller uses separate roots for the migration source and for reopening
// Go exports, so the second pass cannot silently reuse the first installation.
Future<void> main(List<String> args) async {
  final engine = await TavernEngine.openDirectory(Directory(args[0]), clock: () => _at);
  try {
    if (args.length == 2) {
      final first = await engine.importGameplayPack(_pack(1));
      await engine.importGameplayPack(_pack(2));
      await engine.removeGameplayPackVersion(first.ref, expected: first.version.availability, operationId: 'remove');
    } else {
      for (final path in args.skip(2)) {
        final imported = await engine.importGameplayPack(await File(path).readAsBytes());
        if (imported.reused) throw StateError('Expected a new version.');
      }
    }
    if ((await engine.watchCharacters().first).isNotEmpty) throw StateError('Pack cast escaped into the library.');
    final versions = await engine.listGameplayPacks(includeRemoved: true);
    final rows = [for (final version in versions) await _snapshot(engine, version)];
    await File(args[1]).writeAsString(jsonEncode(rows));
  } finally {
    await engine.close();
  }
}
