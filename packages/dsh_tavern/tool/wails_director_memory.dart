import 'dart:convert';
import 'dart:io';

import 'package:dsh_tavern/dsh_tavern.dart';
import 'package:sqlite3/sqlite3.dart';

typedef _Json = Map<String, Object?>;

// There is no public writer for legacy memories. Seed the same frozen
// schema used by stage1_tool_store_test, before the origin column existed.
Future<void> _legacy(Directory root) async {
  await root.create();
  final card = await CharacterLibrary(root).importCard(
    utf8.encode('{"spec":"chara_card_v3","spec_version":"3.0","data":{"name":"Guide","first_mes":"Hello"}}'),
  );
  final db = sqlite3.open('${root.path}/tavern.sqlite3');
  try {
    db.execute(await File('test/fixtures/t24_schema_v4.sql').readAsString());
    db.execute("INSERT INTO chats(id,character_id,title,created_at,updated_at) VALUES('main',?,'Story',1,1)", [
      card.id,
    ]);
    db.execute(
      "INSERT INTO nodes(id,chat_id,depth,role,speaker,text,at) VALUES('root','main',1,'character','Guide','Hello',1)",
    );
    db.execute("UPDATE chats SET selected_root_id='root',current_leaf_id='root' WHERE id='main'");
    void memory(int row, String id, String raw) =>
        db.execute("INSERT INTO memories(rowid,id,chat_id,entry_json) VALUES(?,?,'main',?)", [row, id, raw]);
    memory(
      40,
      'private-a',
      '{"content":"private-body-A","key":["absent"],"keywords":["signal"],'
          '"constant":false,"pinned":true,"expiresAt":4102444800000}',
    );
    memory(
      10,
      'private-z',
      '{"comment":"private-title","content":"private-body-Z","keywords":["signal"],'
          '"pinned":true,"uid":"forged","world":"forged","unknown":[1,null]}',
    );
    memory(20, 'private-bad', '{private-invalid');
    memory(30, 'private-expired', '{"content":"private-expired","expiresAt":1}');
    memory(50, 'private-double', '{"content":"private-double","expiresAt":4102444800000.0}');
  } finally {
    db.close();
  }
}

// Only the model stream is local. Inspect the public director request and
// let the real tool pipeline stage a branch-bound remember proposal.
class _Provider extends TavernModelClient {
  Set<String> catalog = {};

  @override
  Stream<ModelDelta> generate({
    required TavernModelConfig config,
    required _Json body,
    required ModelCancellation cancellation,
    void Function(int attempt)? onRequestStarted,
  }) async* {
    final tools = (body['tools'] as List<Object?>? ?? []).cast<_Json>();
    if (tools.any((tool) => (tool['function']! as _Json)['name'] == 'direct')) {
      final prompt = (body['messages']! as List<Object?>).cast<_Json>().last['content']! as String;
      final items = (jsonDecode(prompt) as _Json)['catalog']! as List<Object?>;
      catalog = {
        for (final item in items.cast<_Json>())
          if ((item['reference']! as _Json)['kind'] == 'memory') (item['reference']! as _Json)['id']! as String,
      };
      yield ModelToolFragment(
        index: 0,
        id: 'plan',
        type: 'function',
        name: 'direct',
        arguments: jsonEncode({
          'notes': '',
          'beat': '',
          'prefetch': [],
          'suggestions': [
            for (var i = 0; i < 3; i++) {'text': 'option $i', 'risk': ''},
          ],
          'events': [],
        }),
      );
      yield ModelFinished('tool_calls');
      return;
    }
    yield ModelToolFragment(
      index: 0,
      id: 'record',
      type: 'function',
      name: 'remember',
      arguments: '{"text":"private-branch-only","keywords":["signal"]}',
    );
    yield ModelFinished('stop');
  }
}

Future<void> main(List<String> args) async {
  final root = Directory(args[1]);
  await _legacy(Directory(args[0]));
  await _legacy(root);
  final provider = _Provider();
  Future<TavernEngine> open() => TavernEngine.openDirectory(
    root,
    modelClient: provider,
    config: TavernModelConfig(apiKey: () async => null),
  );
  final engine = await open();
  final String memoryId;
  try {
    await engine.setToolPolicy({
      'remember': {'allow': true, 'mode': 'ask'},
    });
    final run = await engine.runDirector('main');
    if (!run.success || provider.catalog.length != 2 || !provider.catalog.containsAll(['private-z', 'private-a'])) {
      throw StateError('Unexpected legacy director catalog after upgrade.');
    }
    final turn = (await engine.send('main', 'signal').toList()).whereType<TavernTurnDone>().single;
    final activated = engine.inspect('main')!.worldInfo.activated;
    if (activated.single.uid != 'private-z' || activated.single.bookId != 'dshgo:memory:main') {
      throw StateError('Unexpected legacy memory activation.');
    }
    final proposal = (await engine.readToolTurn(turn.logicalTurnId!))!.proposals.single;
    final decision = await engine.resolveMemoryProposal(
      proposal.proposalId,
      decisionId: 'accept',
      expectedVersion: proposal.version,
      decision: TavernMemoryDecision.accept,
      expectedContextAnchor: proposal.contextAnchor,
    );
    if (decision.record.outcome != 'accepted') throw StateError('Remember proposal was not accepted.');
    memoryId = decision.record.memoryId!;
  } finally {
    await engine.close();
  }
  final reopened = await open();
  try {
    final run = await reopened.runDirector('main');
    if (!run.success || provider.catalog.length != 3 || !provider.catalog.contains(memoryId)) {
      throw StateError('The real branch-bound fact was unavailable after reopen.');
    }
  } finally {
    await reopened.close();
  }
}
