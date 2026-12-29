import 'dart:convert';
import 'dart:io';

import 'package:dsh_tavern/dsh_tavern.dart';

typedef _Json = Map<String, Object?>;

// Exercise the nested tool execution, malformed sibling and rule receipts
// from t17_engine_tools_test.dart with a real chat store.
class _Provider extends TavernModelClient {
  @override
  Stream<ModelDelta> generate({
    required TavernModelConfig config,
    required _Json body,
    required ModelCancellation cancellation,
    void Function(int attempt)? onRequestStarted,
  }) async* {
    final tools = (body['tools']! as List<Object?>).cast<_Json>();
    if (!tools.any((t) => (t['function']! as _Json)['name'] == 'update_state')) {
      throw StateError('No offered state tool.');
    }
    yield ModelText('Dart reply');
    yield ModelToolFragment(
      index: 0,
      id: 'private-id',
      type: 'function',
      name: 'update_state',
      arguments: jsonEncode({
        'ops': [
          {'op': 'add', 'path': '/n', 'from': 4, 'value': 8, 'why': 'private-why'},
          {'op': 'set', 'path': '/private-missing', 'value': 'private-value', 'why': 'private-reason'},
        ],
      }),
    );
    yield ModelToolFragment(
      index: 1,
      id: 'private-invalid',
      type: 'function',
      name: 'update_state',
      arguments: '{"ops":[private-incomplete',
    );
    yield ModelFinished('tool_calls');
  }
}

Future<void> main(List<String> args) async {
  final engine = await TavernEngine.openDirectory(
    Directory(args.single),
    config: TavernModelConfig(apiKey: () async => null, deepseek: true, thinking: false),
    modelClient: _Provider(),
  );
  try {
    final card = await engine.importCard(
      utf8.encode(
        jsonEncode({
          'spec': 'chara_card_v3',
          'spec_version': '3.0',
          'data': {
            'name': 'Guide',
            'first_mes': 'Welcome',
            'extensions': {
              'dshgo': {
                'v': 1,
                'state': {
                  'schema': {
                    'type': 'object',
                    'required': ['n', 'ticks'],
                    'properties': {
                      'n': {'type': 'integer', 'default': 0, 'x-dsh-step': 5},
                      'ticks': {
                        'type': 'integer',
                        'default': 0,
                        'x-dsh-by': ['rules', 'user'],
                      },
                    },
                  },
                  'rules': [
                    {
                      'id': 'private-rule',
                      'when': true,
                      'once': true,
                      'do': [
                        {
                          'type': 'state',
                          'ops': [
                            {'op': 'add', 'path': '/ticks', 'value': 1, 'why': 'private-action'},
                          ],
                        },
                      ],
                    },
                  ],
                },
              },
            },
          },
        }),
      ),
    );
    final chat = await engine.createChat(card.id);
    final events = await engine.send(chat, '').toList();
    if (events.whereType<TavernTurnDone>().length != 1) throw StateError('Incomplete state turn.');
    final state = (await engine.readState(chat)).values! as _Json;
    if (state['n'] != 5 || state['ticks'] != 1) throw StateError('State tool or rule failed.');
    if (!(await engine.setStateValue(chat, '/n', 3)).applied) throw StateError('Manual edit failed.');
    final tools = (await engine.readAgentRuns(chat)).where((r) => r.kind == 'state.tool');
    final execution = tools.singleWhere((r) => r.result['committed'] == true).result['execution']! as _Json;
    if (tools.length != 2 || execution['acceptedCount'] != 1 || execution['rejectedCount'] != 1) {
      throw StateError('Unexpected tool receipts.');
    }
  } finally {
    await engine.close();
  }
}
