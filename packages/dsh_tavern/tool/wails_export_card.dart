import 'dart:convert';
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
      final draft = await engine.createAuthoringDraft([
        TavernAuthoringTarget(kind: TavernAuthoringTargetKind.character, id: card.id),
      ]);
      final source = TavernCastSource.card(card: draft.sources.single);
      for (final entry in const {'pilot': 'Pilot', 'mate': 'First mate'}.entries) {
        final adopted = await engine.importDshgoCastMember(source, entry.key, operationId: 'standalone-${entry.key}');
        final child = await engine.exportCard(adopted.mapping!.characterId, format: TavernCardFormat.json);
        final data = jsonDecode(utf8.decode(child))['data'];
        if (entry.key == 'pilot') {
          final depth = data['extensions']['depth_prompt'];
          final book = data['character_book'];
          final rule = book['entries'].single;
          if (data['extensions']['talkativeness'] != 0.7 ||
              depth['prompt'] != 'Look to port' ||
              depth['depth'] != 2 ||
              depth['role'] != 'system' ||
              book['name'] != 'Log' ||
              rule['id'] != 11 ||
              rule['content'] != 'Turn east' ||
              rule['keys'].single != 'lighthouse' ||
              rule['extensions']['sticky'] != 1) {
            throw StateError('The cast member lost its own lorebook or depth prompt.');
          }
        }
        final uri = data['assets'][0]['uri'] as String;
        final format = entry.key == 'pilot' ? 'jpeg' : 'png';
        if (adopted.receipt.committed != true ||
            data['name'] != entry.value ||
            !uri.startsWith('data:image/$format;base64,')) {
          throw StateError('Could not adopt an exported cast member.');
        }
      }
      return;
    }
    final pack = await engine.importGameplayPack(await File(args[2]).readAsBytes());
    final adopted = await engine.importDshgoCastMember(
      TavernCastSource.pack(packRef: pack.ref),
      'pilot',
      operationId: 'original-pilot',
    );
    final mapping = adopted.mapping!;
    final scope = TavernPackScopeTarget(kind: TavernGameplayScope.character, targetId: card.id);
    final result = await engine.updateGameplayBindings(
      scope,
      expected: (await engine.readGameplayBindings(scope)).token,
      operationId: 'bind',
      edits: [
        TavernPackBindingCreate(
          clientKey: 'pack',
          packRef: pack.ref,
          castImports: {'pilot': TavernCastImportRef(domainId: mapping.domainId, operationId: mapping.operationId)},
        ),
      ],
    );
    final request = TavernGameplayExportRequest.character(
      context: TavernGameplayContext(characterId: card.id),
      format: TavernCardFormat.json,
      at: DateTime.utc(2026, 11, 14),
      packResources: [
        for (final local in ['world', 'rule', 'scene', 'portrait'])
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
