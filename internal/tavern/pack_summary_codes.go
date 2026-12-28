package tavern

// The historical inspection is independent of the archive digest. Even a
// syntactically valid identifier may be private text. Keep unknown findings
// visible as a single warning without forwarding their payload to the bridge.
func publicPackCode(raw any) string {
	code, _ := raw.(string)
	switch code {
	case "":
		return ""
	// Go binding receipts.
	case "invalid_cast_import", "cast_import_not_found", "cast_import_not_adopted",
		"cast_import_mismatch", "cast_source_version_mismatch":
		return code
	// Go packDefinitionIssues and Dart inspectDshgoExtension.
	case "dshgo_shape", "dshgo_version", "dshgo_director_shape", "director_shape", "director_protected",
		"dshgo_cast_shape", "dshgo_cast_id", "dshgo_cast_card", "invalid_director_every", "invalid_card_tool_policy",
		"state_shape", "state_version", "state_unknown", "pointer", "pointer_escape",
		"schema_shape", "schema_limit", "schema_hidden", "schema_permission", "schema_definition",
		"schema_unsupported", "schema_unknown", "schema_annotation", "schema_pin", "schema_show",
		"rules_shape", "rules_limit", "rule_shape", "rule_duplicate_id", "rule_action", "rule_unknown",
		"logic_limit", "logic_json", "logic_operator", "logic_dynamic_var",
		"story_shape", "story_version", "story_declaration_limit", "story_definition_limit", "story_annotation",
		"story_outline", "story_tension", "story_condition", "story_acts", "story_act", "story_act_id",
		"story_act_text", "story_act_turns", "story_endings", "story_ending", "story_ending_id",
		"story_ending_title", "story_ending_when",
		"card_events_version", "card_events_shape", "card_events_size", "card_events_rules",
		"card_events_rules_limit", "card_events_unknown", "card_event_rule", "card_event_duplicate_id",
		"card_event_expect", "card_event_action", "card_event_unknown",
		"secret_state_identity", "secret_version", "secret_shape", "secret_size", "secret_slots",
		"secret_slots_limit", "secret_state_definition", "secret_slot", "secret_slot_string",
		"secret_duplicate_id", "secret_duplicate_path", "secret_entity_overlap", "secret_release",
		"secret_sink", "secret_sink_path", "secret_sink_permission", "secret_sink_type",
		"secret_unbound", "secret_unbound_null", "secret_unknown", "secret_protection_unknown":
		return code
	// Character, lorebook and regex intake findings from both engines.
	case "helper-script-not-executed", "helper-variables-not-applied", "embedded-script-not-executed",
		"event-script-not-executed", "javascript-url-not-executed", "cross-message-style", "macro-banned-no-effect",
		"invalid-world-book", "wi-invalid-book", "wi-invalid-book-field", "wi-invalid-content",
		"wi-invalid-entry", "wi-invalid-entries", "wi-invalid-extensions", "wi-invalid-entry-priority",
		"wi-invalid-key", "wi-invalid-key-list", "wi-invalid-trigger", "wi-invalid-trigger-list",
		"wi-invalid-automation-id", "wi-invalid-vector-flag", "wi-invalid-decorator-syntax", "wi-invalid-decorator-value",
		"wi-book-recursion-setting-ignored", "wi-book-scan-depth-ignored", "wi-book-token-budget-ignored",
		"wi-shadowed-entry", "wi-entry-priority-ignored", "wi-automation-unavailable", "wi-vector-activation-unavailable",
		"wi-generation-trigger-unavailable", "wi-unknown-generation-trigger", "wi-unknown-field-preserved",
		"wi-unknown-decorator-preserved", "wi-duplicate-decorator-conditional", "wi-decorator-context-required",
		"wi-instruct-decorator-inapplicable", "wi-regex-exclude-ignored", "wi-outlet-role-unapplied", "wi-outlet-trim-unapplied",
		"invalid-rule-list", "invalid-rule", "invalid-script", "invalid-pattern", "incompatible-pattern",
		"unsupported-flags", "literal-fallback", "invalid-literal", "runtime-check", "pattern-limit", "timeout",
		"worker-busy", "worker-closed", "worker-error", "worker-exited", "worker-start-failed",
		"worker-start-timeout", "worker-transport", "worker-unavailable":
		return code
	default:
		return "unknown-diagnostic"
	}
}
