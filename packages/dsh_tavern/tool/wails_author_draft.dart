import 'dart:convert';
import 'dart:io';

import 'package:dsh_tavern/dsh_tavern.dart';

Future<(String, String)> _save(Directory root) async {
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
    return (saved.id, await _saveBooks(root, engine, target));
  } finally {
    await engine.close();
  }
}

Future<void> main(List<String> args) async {
  final root = Directory(args[0]);
  if (args.length == 3) return _saveMedia(root, args[1], File(args[2]));
  final (id, books) = await _save(root);
  final engine = await TavernEngine.openDirectory(root);
  try {
    final draft = (await engine.readAuthoringDraft(id))!;
    Future<void> single(String suffix, List<String> changes, List<String> roots) async {
      final request = TavernGameplayExportRequest.packFromDraft(
        draftId: draft.id,
        draftRevision: draft.draftRevision,
        physicalResourceId: draft.sources.single.physicalResourceId,
        changeIds: changes,
        packId: 'saved',
        packVersion: '1',
        schemaRoots: roots,
        draftResources: const [],
        at: DateTime.utc(2026, 11, 14),
      );
      final preview = await engine.previewGameplayExport(request);
      final archive = await engine.exportGameplayPackFromDraft(request, expectedPreviewId: preview.previewId);
      await File('${args[1]}$suffix').writeAsBytes(archive);
    }

    await single('', [for (final c in draft.changes) c.id], ['/a~1b~0c']);
    await single('.partial', ['obsolete', 'schema'], ['/a~1b~0c']);
    await single('.base', [], []);
    await _exportBooks(engine, books, File('${args[1]}.books'));
    await _exportBooks(engine, books, File('${args[1]}.books.partial'), ['own', 'extra', 'entry']);
    await _saveNewBooks(root, engine, args[1]);
  } finally {
    await engine.close();
  }
  await _saveMultiple(Directory('${args[1]}.multi'), args[1]);
}

Future<void> _saveMedia(Directory root, String output, File charx) async {
  final engine = await TavernEngine.openDirectory(root);
  try {
    final card = await engine.importCard(await charx.readAsBytes(), fileName: 'private-source.charx');
    final target = TavernAuthoringTarget(kind: TavernAuthoringTargetKind.character, id: card.id);
    final stale = await engine.createAuthoringDraft([target]);
    await engine.updateCharacterFields(card.id, {'description': 'private-revision'});
    final current = await engine.createAuthoringDraft([target]);
    final draft = await engine.editAuthoringDraft(
      current.id,
      draftRevision: current.draftRevision,
      changes: [
        TavernAuthoringChange(
          id: 'note',
          physicalResourceId: target.physicalResourceId,
          path: '/data/extensions/dshgo/note',
          operation: TavernAuthoringChangeKind.set,
          value: 'private-unselected',
        ),
      ],
    );
    TavernGameplayExportRequest request(TavernAuthoringDraft source) => TavernGameplayExportRequest.packFromDraft(
      draftId: source.id,
      draftRevision: source.draftRevision,
      physicalResourceId: target.physicalResourceId,
      changeIds: const [],
      schemaRoots: const [],
      packId: 'media',
      packVersion: '1',
      at: DateTime.utc(2026, 11, 14),
      draftResources: [
        TavernGameplayDraftResource.asset(
          physicalResourceId: target.physicalResourceId,
          assetUri: 'embeded://art/scene.png',
          media: TavernAuthoringMediaSelection.currentSource,
          localId: 'asset-1',
          path: 'assets/1.png',
        ),
      ],
      references: [
        for (final pointer in ['/theme/background', '/cast/0/sprites'])
          {'kind': 'asset', 'source': 'self', 'pointer': pointer, 'localId': 'asset-1'},
      ],
    );
    try {
      await engine.previewGameplayExport(request(stale));
      throw StateError('A changed character was accepted for current media.');
    } on TavernAuthoringException catch (e) {
      if (e.code != 'authority_conflict') rethrow;
    }
    final intent = request(draft);
    final p = await engine.previewGameplayExport(intent);
    await File(output).writeAsBytes(await engine.exportGameplayPackFromDraft(intent, expectedPreviewId: p.previewId));
  } finally {
    await engine.close();
  }
}

Future<void> _saveMultiple(Directory root, String path) async {
  final engine = await TavernEngine.openDirectory(root);
  try {
    Future<TavernAuthoringTarget> card(String name) async {
      final imported = await engine.importCard(
        utf8.encode(
          jsonEncode({
            'spec': 'chara_card_v3',
            'spec_version': '3.0',
            'data': {'name': name, 'description': 'private-$name', 'extensions': <String, Object?>{}},
          }),
        ),
      );
      return TavernAuthoringTarget(kind: TavernAuthoringTargetKind.character, id: imported.id);
    }

    final a = await card('First');
    final b = await card('Second');
    final book = await engine.importLorebook(
      '{"name":"Original","entries":{"key":{"uid":8,"content":"private-entry"}}}',
      fileName: 'private-file.json',
    );
    final world = TavernAuthoringTarget(kind: TavernAuthoringTargetKind.lorebook, id: book.book.id);
    final captured = await engine.createAuthoringDraft([a, world, b]);
    TavernAuthoringChange change(
      String id,
      TavernAuthoringTarget target,
      String path,
      Object value, [
      List<String> deps = const [],
    ]) => TavernAuthoringChange(
      id: id,
      physicalResourceId: target.physicalResourceId,
      path: path,
      operation: TavernAuthoringChangeKind.set,
      value: value,
      dependsOn: deps,
    );
    final draft = await engine.editAuthoringDraft(
      captured.id,
      draftRevision: captured.draftRevision,
      changes: [
        change('rename', a, '/data/name', 'Saved'),
        change('first', a, '/data/extensions/dshgo', {'v': 1, 'first': 9007199254740993}),
        change('second', b, '/data/extensions/dshgo', {'v': 1, 'second': true}, ['first']),
        change('world', world, '/book/name', 'Revised'),
      ],
    );
    Future<void> primary(TavernAuthoringTarget target, String suffix, List<String> changes) async {
      final request = TavernGameplayExportRequest.packFromDraft(
        draftId: draft.id,
        draftRevision: draft.draftRevision,
        physicalResourceId: target.physicalResourceId,
        changeIds: changes,
        packId: 'multiple',
        packVersion: '1',
        schemaRoots: const [],
        draftResources: [
          TavernGameplayDraftResource.json(
            physicalResourceId: world.physicalResourceId,
            pointer: '/book',
            localId: 'lorebook-1',
            kind: 'lorebook',
            path: 'lorebooks/1.json',
            entries: const [TavernGameplayExportEntry(localId: 'entry-key', pointer: '/entries/key')],
          ),
        ],
        at: DateTime.utc(2026, 11, 14),
      );
      final preview = await engine.previewGameplayExport(request);
      await File(
        '$path.primary.$suffix',
      ).writeAsBytes(await engine.exportGameplayPackFromDraft(request, expectedPreviewId: preview.previewId));
    }

    for (final (i, target) in [a, b].indexed) {
      await primary(target, '$i', [for (final c in draft.changes) c.id]);
    }
    await primary(b, 'partial', ['second', 'first']);
    try {
      await primary(b, 'rejected', ['second']);
      throw StateError('Missing cross-source dependency was accepted.');
    } on TavernAuthoringException catch (e) {
      if (e.code != 'missing_dependency') rethrow;
    }
    Future<TavernAuthoringSaveAsReceipt> save(TavernAuthoringTarget target, String operation) =>
        engine.saveAuthoringAsNew(
          draft.id,
          draftRevision: draft.draftRevision,
          physicalResourceId: target.physicalResourceId,
          changeIds: [
            for (final c in draft.changes)
              if (c.physicalResourceId == target.physicalResourceId) c.id,
          ],
          media: TavernAuthoringMediaSelection.none,
          operationId: operation,
        );
    final saved = await save(a, 'copy-card');
    await File('${root.path}/characters/${saved.newTarget!.id}/card.json').copy('$path.copy');
    final local = await save(world, 'copy-book');
    await File('${root.path}/lorebooks/${local.newTarget!.id}.json').copy('$path.local');
    try {
      await save(b, 'dependent-card');
      throw StateError('Cross-source Save As unexpectedly accepted.');
    } on TavernAuthoringException catch (e) {
      if (e.code != 'missing_dependency') rethrow;
    }
  } finally {
    await engine.close();
  }
}

Future<String> _saveBooks(Directory root, TavernEngine engine, TavernAuthoringTarget card) async {
  const raw = TavernAuthoringTarget(kind: TavernAuthoringTargetKind.lorebook, id: 'raw');
  const extra = TavernAuthoringTarget(kind: TavernAuthoringTargetKind.lorebook, id: 'extra');
  await engine.putLorebook(raw.id, {'entries': {}});
  final file = File('${root.path}/lorebooks/raw.json');
  await file.writeAsBytes(
    utf8.encode('\uFEFF{\r\n "name":"Raw", "entries":{"a/b~c":{"uid":8,"content":"private-raw"}}\r\n}\r\n'),
  );
  final imported = await engine.importLorebook(
    jsonEncode({
      'name': 'Original',
      'entries': [
        {
          'id': 'first',
          'keys': ['test'],
          'content': 'private-original',
        },
      ],
      'future': [9007199254740993, false, null],
    }),
    fileName: 'private-source.json',
  );
  final wrapped = TavernAuthoringTarget(kind: TavernAuthoringTargetKind.lorebook, id: imported.book.id);
  await engine.putLorebook(extra.id, {
    'name': 'Extra',
    'entries': {
      '7': {'uid': 7, 'content': 'private-unselected'},
    },
  });
  await engine.createAuthoringDraft([raw, wrapped]);
  final seed = await engine.createAuthoringSeed(
    TavernAuthoringSeedInput(
      kind: TavernAuthoringTargetKind.lorebook,
      fileName: 'private-file.json',
      bytes: utf8.encode(
        '\uFEFF{"format":"dshgo-lorebook","version":1,"vendor":{"keep":null},"book":{"name":"Seed","entries":42}}',
      ),
    ),
  );
  await engine.editAuthoringDraft(
    seed.id,
    draftRevision: seed.draftRevision,
    changes: [
      TavernAuthoringChange(
        id: 'repair',
        physicalResourceId: seed.sources.single.physicalResourceId,
        path: '/book/entries',
        operation: TavernAuthoringChangeKind.set,
        value: {
          'item': {'content': 'private-seed', 'future': 9007199254740993},
        },
      ),
    ],
  );
  final captured = await engine.createAuthoringDraft([raw, extra, card, wrapped]);
  TavernAuthoringChange write(
    String id,
    TavernAuthoringTarget target,
    String path,
    Object value, [
    List<String> deps = const [],
  ]) => TavernAuthoringChange(
    id: id,
    physicalResourceId: target.physicalResourceId,
    path: path,
    operation: TavernAuthoringChangeKind.set,
    value: value,
    dependsOn: deps,
  );
  final saved = await engine.editAuthoringDraft(
    captured.id,
    draftRevision: captured.draftRevision,
    changes: [
      write('title', wrapped, '/book/name', 'Revised'),
      write('entry', wrapped, '/book/entries/0', {
        'id': 'first',
        'keys': ['saved'],
        'content': 'intermediate',
        'unknown': {'z': 1, 'a': 2},
      }),
      write('extra', extra, '/name', 'Excluded', ['entry']),
      write('own', card, '/data/extensions/dshgo', {'v': 1, 'future': true}, ['extra']),
      write('final', wrapped, '/book/entries/0/content', 'private-revised', ['own']),
    ],
  );
  await engine.putLorebook(raw.id, {'name': 'Current', 'entries': {}});
  return saved.id;
}

Future<void> _saveNewBooks(Directory root, TavernEngine engine, String path) async {
  for (final item in await engine.listAuthoringDrafts()) {
    if (item.targets.any((t) => t.kind != TavernAuthoringTargetKind.lorebook)) continue;
    final draft = (await engine.readAuthoringDraft(item.id))!;
    for (final (i, source) in draft.sources.indexed) {
      final key = '${draft.sources.length}.$i';
      final saved = await engine.saveAuthoringAsNew(
        draft.id,
        draftRevision: draft.draftRevision,
        physicalResourceId: source.physicalResourceId,
        changeIds: [
          for (final c in draft.changes)
            if (c.physicalResourceId == source.physicalResourceId) c.id,
        ],
        operationId: 'save-book-$key',
        media: source.origin == TavernAuthoringSourceOrigin.seed
            ? TavernAuthoringMediaSelection.seedCaptured
            : TavernAuthoringMediaSelection.none,
      );
      await File('${root.path}/lorebooks/${saved.newTarget!.id}.json').copy('$path.book.$key');
    }
  }
}

Future<void> _exportBooks(TavernEngine engine, String id, File file, [List<String>? changes]) async {
  final draft = (await engine.readAuthoringDraft(id))!;
  final request = TavernGameplayExportRequest.packFromDraft(
    draftId: draft.id,
    draftRevision: draft.draftRevision,
    physicalResourceId: draft.sources
        .singleWhere((s) => s.target.kind == TavernAuthoringTargetKind.character)
        .physicalResourceId,
    changeIds: changes ?? [for (final change in draft.changes) change.id],
    packId: 'saved',
    packVersion: '1',
    schemaRoots: const [],
    draftResources: [
      const TavernGameplayDraftResource.json(
        physicalResourceId: 'lorebook:raw',
        pointer: '',
        localId: 'lorebook-1',
        kind: 'lorebook',
        path: 'lorebooks/1.json',
        entries: [TavernGameplayExportEntry(localId: 'entry-a/b~c', pointer: '/entries/a~1b~0c')],
      ),
      TavernGameplayDraftResource.json(
        physicalResourceId: draft.sources.singleWhere((s) => s.sourceFormat == 'dshgo-lorebook').physicalResourceId,
        pointer: '/book',
        localId: 'lorebook-2',
        kind: 'lorebook',
        path: 'lorebooks/2.json',
        entries: const [TavernGameplayExportEntry(localId: 'entry-first', pointer: '/entries/0')],
      ),
    ],
    at: DateTime.utc(2026, 11, 14),
  );
  final preview = await engine.previewGameplayExport(request);
  await file.writeAsBytes(await engine.exportGameplayPackFromDraft(request, expectedPreviewId: preview.previewId));
}
