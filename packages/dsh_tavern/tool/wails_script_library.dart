import 'dart:io';

import 'package:dsh_tavern/dsh_tavern.dart';

Future<void> main(List<String> args) async {
  final engine = await TavernEngine.openDirectory(Directory(args[0]));
  try {
    await engine.importGlobalScripts(await File(args[1]).readAsString());
    await File(args[2]).writeAsString(await engine.exportGlobalScripts());
  } finally {
    await engine.close();
  }
}
