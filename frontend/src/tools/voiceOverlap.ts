// These controls apply only to a phrase that started over a spoken reply.
// In the ordinary listening phase "stop" and "yes" are regular messages.
const stops = new Set([
  "停",
  "停下",
  "停一下",
  "先停",
  "先停一下",
  "等一下",
  "等等",
  "等会",
  "等会儿",
  "别说了",
  "不用说了",
  "打住",
  "好了好了",
  "stop",
  "wait",
  "holdon",
  "para",
  "espera",
  "стоп",
  "подожди",
  "止めて",
  "待って",
  "멈춰",
  "잠깐",
])
const acknowledgments = [
  "嗯哼",
  "嗯",
  "哦",
  "噢",
  "喔",
  "啊",
  "呃",
  "对",
  "是的",
  "是",
  "好的",
  "好",
  "行",
  "明白",
  "了解",
  "可以",
  "没错",
  "mmhmm",
  "mhm",
  "uhhuh",
  "okay",
  "ok",
  "yeah",
  "yes",
  "yep",
  "right",
  "sure",
  "gotit",
  "isee",
  "sí",
  "vale",
  "да",
  "ага",
  "хорошо",
  "はい",
  "うん",
  "네",
  "응",
]

const plain = (text: string) => text.toLowerCase().replace(/[^\p{L}\p{N}]/gu, "")

export function overWords(text: string, playback: string) {
  let rest = plain(text)
  if (stops.has(rest)) return "stop"
  if (plain(playback).includes(rest)) return "continue"
  while (rest) {
    const word = acknowledgments.find(item => rest.startsWith(item))
    if (!word) return "speech"
    rest = rest.slice(word.length)
  }
  return "continue"
}
