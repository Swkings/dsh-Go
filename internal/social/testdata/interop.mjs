// Test-only keys are passed through stdin. stdout carries only the encrypted reply.
import { readFileSync } from "node:fs";
import { NoiseSession } from "../../../runtime/agent-host/lib/gateway/noise.js";
import { canonicalJson, verifyFishCard } from "../../../services/share-worker/src/fish-canonical.ts";

const { key, receiver, frame } = JSON.parse(readFileSync(0, "utf8"));
const privateKey = Buffer.from(key, "base64url");
const prologue = id => Buffer.from("dsh.fish.mail.v1\n" + id);
const incoming = new NoiseSession({ initiator: false, privateKey, prologue: prologue(receiver.fishId) });
const payload = incoming.readHandshake(Buffer.from(frame, "base64url")).toString("utf8");
const mail = JSON.parse(payload);
if (mail.v !== 1 || mail.at !== 123 || mail.kind !== "card" || payload !== canonicalJson(mail)
    || mail.from.publicKey !== incoming.remoteStatic.toString("base64url")
    || !await verifyFishCard(mail.from, mail.from.fishId)
    || !await verifyFishCard(receiver, receiver.fishId)) {
  throw new Error("Incompatible signed card or mail");
}

const outgoing = new NoiseSession({
  initiator: true, privateKey, remotePublicKey: incoming.remoteStatic, prologue: prologue(mail.from.fishId),
});
const reply = { v: 1, kind: "card", from: receiver, at: 567, body: {} };
process.stdout.write(outgoing.writeHandshake(Buffer.from(JSON.stringify(reply))));
