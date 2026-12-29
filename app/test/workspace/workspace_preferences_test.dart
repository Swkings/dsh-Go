import 'dart:convert';
import 'dart:io';

import 'package:dsh_app/state/hosts_state.dart';
import 'package:dsh_app/state/workspaces_state.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('Go imports the workspace keys and JSON written by this client', () {
    final views = {
      HostRef.thisComputer: const WorkspacePrefs(
        selected: 'old-choice',
        pinned: ['b', 'a', 'missing'],
        groups: {'a': '开发👩‍💻', 'c': '研究', 'missing': '未找到'},
        recent: ['/old/folder'],
      ),
      HostRef.local: const WorkspacePrefs(pinned: ['c']),
      const HostRef.computer('other'): const WorkspacePrefs(groups: {'b': 'Other'}),
    };
    final expected = {
      for (final entry in views.entries)
        'flutter.${WorkspacePrefsController.keyFor(entry.key)}': jsonEncode(entry.value.toJson()),
    };
    final fixture = File('test/workspace/workspace_preferences.json');
    expect(jsonDecode(fixture.readAsStringSync()), expected);
  });
}
