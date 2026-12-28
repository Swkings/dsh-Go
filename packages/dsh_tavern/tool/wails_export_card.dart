import 'dart:io';

import 'package:dsh_tavern/dsh_tavern.dart';

// The second invocation has no installed packs. A standalone JSON card must
// import into a fresh original library with no supplementary files.
Future<void> main(List<String> args) async {
  final engine = await TavernEngine.openDirectory(Directory(args[0]));
  try {
    final card = await engine.importCard(await File(args[1]).readAsBytes());
    if (args.length == 2) {
      final chat = await engine.createChat(card.id);
      final registry = (await engine.readDirector(chat)).eventRules;
      final first = await engine.setStateValue(chat, '/count', 2);
      final next = await engine.setStateValue(chat, '/count', 3);
      if (registry?['executable'] != true ||
          !first.applied ||
          !next.applied ||
          (first.snapshot.values as Map)['cargo'] != 5 ||
          (next.snapshot.values as Map)['cargo'] != 5) {
        throw StateError('Failed to read event registry or settle the exported once rule.');
      }
      return;
    }
    final pack = await engine.importGameplayPack(await File(args[2]).readAsBytes());
    final scope = TavernPackScopeTarget(kind: TavernGameplayScope.character, targetId: card.id);
    final result = await engine.updateGameplayBindings(
      scope,
      expected: (await engine.readGameplayBindings(scope)).token,
      operationId: 'bind',
      edits: [TavernPackBindingCreate(clientKey: 'pack', packRef: pack.ref)],
    );
    final request = TavernGameplayExportRequest.character(
      context: TavernGameplayContext(characterId: card.id),
      format: TavernCardFormat.json,
      at: DateTime.utc(2026, 11, 14),
      packResources: [
        for (final local in ['world', 'rule', 'scene'])
          TavernGameplayPackResourceRef(bindingId: result.createdBindings['pack']!, localId: local),
      ],
      copyCardMedia: false,
    );
    final preview = await engine.previewGameplayExport(request);
    await File(
      args[3],
    ).writeAsBytes(await engine.exportCharacterWithPacks(request, expectedPreviewId: preview.previewId));
  } finally {
    await engine.close();
  }
}
