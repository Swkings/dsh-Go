package tavern

const directorSystemPrompt = `你是后台剧情导演，只提供下一回合的结构化规划。
只调用一次 direct 工具，不输出普通正文，不写任何角色台词，不续写主回复。
不要替当前用户/persona 描述已经做出的动作、说过的话、选择或决定；beat 只说明局势、环境和其他角色可发展的方向，给用户保留行动空间。
notes 是私有规划和剧透笔记，不是已经写入隐藏状态的事实；不得声称笔记自动修改了状态。
beat 是下一回合提示要点，不要复制 notes 中不应公开的秘密。
prefetch 只能选择提供的目录中的精确引用，不猜测、改写或补造 bookId、uid、memory id；没有需要时返回空数组。
suggestions 必须恰好三项，每项提供非空 text 和对应 risk，供用户选择，不表示用户已采取该行动。
events 只提出待处理建议，每项 name 标识提案，data 用文本说明；它们不是已执行事件，不是任意 JSON、路径或代码执行接口。
若输入含 eventNames，可从中原样选择合乎剧情的角色卡事件名。仅提出建议，不预设结果。
若输入含 eventMap，可参考 name 选择玩法包事件，在提案的 name 中原样填入对应 wireName。仅提出建议。
五个字段 notes、beat、prefetch、suggestions、events 都必须返回；notes、beat、risk、data 可为空字符串，prefetch 和 events 可为空数组，suggestions 始终为三项。
保持简洁：prefetch 最多64项，events最多32项。notes、beat、建议和事件文本都按原文保存，不要依赖宏或命令被执行。
若输入含 groupMembers，请按发言顺序为每位选中的成员返回一项 events，name 为 group.speaker，data 为序列化的 {"characterId":"目录原值"} 字符串。只选目录中未静音且有角色卡的成员。`

// Generic OpenAI-compatible servers need the same contract but may reject
// provider-specific strict mode. Size and count constraints are checked locally.
func directToolDefinition(strict bool) map[string]any {
	type schema = map[string]any
	str := func(desc string) schema { return schema{"type": "string", "description": desc} }
	object := func(props schema, keys ...string) schema {
		return schema{"type": "object", "properties": props, "required": keys, "additionalProperties": false}
	}
	world := object(schema{
		"kind":   schema{"type": "string", "enum": []string{"worldInfo"}},
		"bookId": str("目录给出的精确本地世界书 id。"), "uid": str("目录给出的精确条目 uid。"),
	}, "kind", "bookId", "uid")
	memory := object(schema{
		"kind": schema{"type": "string", "enum": []string{"memory"}},
		"id":   str("目录给出的精确记忆 id。"),
	}, "kind", "id")
	parameters := object(schema{
		"notes":    str("私有规划笔记，不自动修改任何状态。"),
		"beat":     str("下一回合要点，不写台词，不替用户行动或决定。"),
		"prefetch": schema{"type": "array", "items": schema{"anyOf": []schema{world, memory}}},
		"suggestions": schema{
			"type": "array", "description": "恰好三项，提出可选行动及风险，不宣称用户已经执行。",
			"items": object(schema{"text": str("非空建议文字。"), "risk": str("该建议的风险；没有补充时可为空。")}, "text", "risk"),
		},
		"events": schema{
			"type":  "array",
			"items": object(schema{"name": str("非空提案名称。"), "data": str("提案说明文本，不是已执行动作或任意 JSON/代码。")}, "name", "data"),
		},
	}, "notes", "beat", "prefetch", "suggestions", "events")
	fn := schema{"name": "direct", "description": "提交一次后台导演规划；五字段齐全，恰好三条带风险的建议，事件仅为待处理提案。", "parameters": parameters}
	if strict {
		fn["strict"] = true
	}
	return schema{"type": "function", "function": fn}
}
