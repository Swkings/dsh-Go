import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:dsh_remote/dsh_remote.dart';

// No discovery or relay. The isolated Agent Host is reachable only on loopback.
Future<void> main() async {
  final lines = StreamIterator(stdin.transform(utf8.decoder).transform(const LineSplitter()));
  try {
    if (!await lines.moveNext()) throw StateError('missing link');
    final link = GatewayPairLink.tryParse(lines.current)!;
    final local = link.addresses.where((address) => parseGatewayAddress(address)?.host == '127.0.0.1').toList();
    final dialer = GatewayDialer(
      identity: GatewayIdentity.generate(),
      name: 'Dart',
      platform: Platform.operatingSystem,
      finder: (_) async => [],
    );
    final target = GatewayTarget(key: link.key, addresses: local);
    final paired = await dialer.dial(target, pair: link.secret);
    final host = paired.host.id;
    await paired.close();
    if (host != gatewayKeyHash(link.key)) throw StateError('wrong computer');
    stdout.writeln(jsonEncode({'id': host, 'fingerprint': pairingFingerprint(link.key)}));
    await stdout.flush();

    // Keep the device identity in this process until Go has paired and reconnected.
    if (!await lines.moveNext() || lines.current != 'reconnect') throw StateError('missing confirmation');
    final saved = await dialer.dial(target);
    await saved.close();
    if (host != saved.host.id) throw StateError('identity changed');
  } catch (_) {
    exitCode = 1;
  } finally {
    await lines.cancel();
  }
}
