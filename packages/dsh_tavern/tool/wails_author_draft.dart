import 'dart:convert';
import 'dart:io';

import 'package:dsh_tavern/dsh_tavern.dart';

Future<String> _save(Directory root) async {
  final engine = await TavernEngine.openDirectory(root);
  try {
    final card = await engine.importCard(
      utf8.encode(
        jsonEncode({
          'spec': 'chara_card_v3',
          'spec_version': '3.0',
          'data': {
            'name': 'private-original',
            'extensions': {
              'vendor': 'private-extension',
              'dshgo': {
                'v': 1,
                'obsolete': 'private-obsolete',
                'future': [0, null],
              },
            },
          },
        }),
      ),
    );
    final target = TavernAuthoringTarget(kind: TavernAuthoringTargetKind.character, id: card.id);
    final captured = await engine.createAuthoringDraft([target]);
    TavernAuthoringChange write(String id, String path, Object value, [List<String> deps = const []]) =>
        TavernAuthoringChange(
          id: id,
          physicalResourceId: target.physicalResourceId,
          path: path,
          operation: TavernAuthoringChangeKind.set,
          value: value,
          dependsOn: deps,
        );
    const own = '/data/extensions/dshgo';
    final saved = await engine.editAuthoringDraft(
      captured.id,
      draftRevision: captured.draftRevision,
      changes: [
        write('schema', '$own/state', {
          'schema': {
            'type': 'object',
            'properties': {
              'a/b~c': {'type': 'integer', 'maximum': 4},
            },
          },
        }),
        write('rename', '/data/name', 'private-renamed', ['schema']),
        write('limit', '$own/state/schema/properties/a~1b~0c/maximum', 9, ['rename']),
        write('future', '$own/future/0', 9007199254740993),
        TavernAuthoringChange(
          id: 'obsolete',
          physicalResourceId: target.physicalResourceId,
          path: '$own/obsolete',
          operation: TavernAuthoringChangeKind.remove,
        ),
      ],
    );
    // Dropping an unsupported second source would fabricate another usable draft.
    await engine.createAuthoringDraft([
      target,
      const TavernAuthoringTarget(kind: TavernAuthoringTargetKind.regexLibrary, id: 'global'),
    ]);
    return saved.id;
  } finally {
    await engine.close();
  }
}

Future<void> main(List<String> args) async {
  final root = Directory(args[0]);
  final id = await _save(root);
  final engine = await TavernEngine.openDirectory(root);
  try {
    final draft = (await engine.readAuthoringDraft(id))!;
    final request = TavernGameplayExportRequest.packFromDraft(
      draftId: draft.id,
      draftRevision: draft.draftRevision,
      physicalResourceId: draft.sources.single.physicalResourceId,
      changeIds: [for (final change in draft.changes) change.id],
      packId: 'saved',
      packVersion: '1',
      schemaRoots: const ['/a~1b~0c'],
      draftResources: const [],
      at: DateTime.utc(2026, 11, 14),
    );
    final preview = await engine.previewGameplayExport(request);
    final archive = await engine.exportGameplayPackFromDraft(request, expectedPreviewId: preview.previewId);
    await File(args[1]).writeAsBytes(archive);
  } finally {
    await engine.close();
  }
}
