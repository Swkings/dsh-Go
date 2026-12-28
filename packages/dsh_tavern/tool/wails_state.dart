import 'dart:convert';
import 'dart:io';

import 'package:dsh_tavern/dsh_tavern.dart';

Map<String, Object?> _snapshot(TavernStateSnapshot state) => {
  'legacy': state.legacy,
  'initialized': state.initialized,
  'valueExists': state.valueExists,
  'automaticEnabled': state.automaticEnabled,
  'schema': state.schema,
  'values': state.values,
  'initialValuesAvailable': state.initialValuesAvailable,
  'initialValues': state.initialValues,
  'hiddenPaths': state.hiddenPaths,
  'pinPaths': state.pinPaths,
  'changes': state.changes,
  'effects': state.effects,
  'issues': state.issues,
};

Map<String, Object?> _edit(TavernStateEditResult edit) => {
  'applied': edit.applied,
  'changed': edit.changed,
  'snapshot': _snapshot(edit.snapshot),
  'receipts': edit.receipts,
  'issues': edit.issues,
};

Future<void> main(List<String> args) async {
  final engine = await TavernEngine.openDirectory(Directory(args[0]));
  final input = await File(args[1]).readAsBytes();
  final output = File(args[2]);
  try {
    if (args[1].endsWith('.json')) {
      final card = await engine.importCard(input);
      final chat = await engine.createChat(card.id);
      final initial = await engine.readState(chat);
      final seed = await engine.setStateValue(chat, '/count', 1);
      await output.writeAsString(jsonEncode({'initial': _snapshot(initial), 'seed': _edit(seed)}));
    } else {
      final chat = (await engine.watchChats().first).single;
      final continued = await engine.setStateValue(chat.id, '/count', 999);
      final imported = await engine.importChats(chat.characterId, [TavernChatFile(fileName: 'go.jsonl', bytes: input)]);
      final copy = imported.chatIds.single;
      final reopened = await engine.readState(copy);
      final repeated = await engine.setStateValue(copy, '/count', 7);
      await output.writeAsString(
        jsonEncode({'continued': _edit(continued), 'reopened': _snapshot(reopened), 'repeated': _edit(repeated)}),
      );
    }
  } finally {
    await engine.close();
  }
}
