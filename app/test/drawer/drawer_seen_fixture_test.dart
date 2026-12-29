import 'dart:convert';
import 'dart:io';

import 'package:dsh_app/state/hosts_state.dart';
import 'package:dsh_app/state/session_attention_state.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('the Go unread fixture matches the client’s host keys and read times', () {
    final views = {
      HostRef.thisComputer: const DrawerSeen(
        baseline: 20,
        seen: {'explicit': 10, 'viewed': 8, 'old-read': 40, 'new': 99, 'gone': 5},
      ),
      HostRef.local: const DrawerSeen(baseline: 40),
    };
    final expected = {
      for (final entry in views.entries)
        'flutter.${DrawerSeenController.keyFor(entry.key)}': jsonEncode(entry.value.toJson()),
    };
    final fixture = File('test/drawer/drawer_seen.json');
    expect(jsonDecode(fixture.readAsStringSync()), expected);
  });
}
