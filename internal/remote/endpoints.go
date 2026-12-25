// Endpoint policy adapted from packages/dsh_remote/lib/src/carrier/remote_endpoints.dart.
// SPDX-FileCopyrightText: 2026 DSH Remote contributors
// SPDX-License-Identifier: MIT
package remote

import (
	"strings"

	"golang.org/x/mod/semver"
)

func names(list string) map[string]bool {
	result := map[string]bool{}
	for _, s := range strings.Fields(list) {
		result[s] = true
	}
	return result
}

var streams = names(`
$events agentBackends/watch claudeCodeMods/watchBand connectorAccounts/watch connectors/watchServers
deviceHub/presence dsBot/feed hostTerminal/follow hostTerminal/retain job/follow job/list
mcpManager/watch officeKit/generation officeToPdf/generation remoteAccess/follow session/control
session/follow sessionAutoResume/watch speech/follow terminal/follow terminal/retain
userQuestions/attachWait workspace/follow workspaceFiles/changes
`)

var reads = names(`
agentBackends/image agentPresets/list agentPresets/read commands/list connectors/scanImports
credentials/describe directoryPicker/list fileReferences/list llm/listConfigurableProviders
llm/listProviders messageFeedback/list permissionPresets/catalog pluginInventory/list
pluginManager/listBundles pluginManager/listPlugins schedule/list schedule/catalog schedule/history
session/attachment session/list session/page session/projections session/search session/modelCatalog
models/catalog sessionReferenceResolver/candidates settings/describe skills/list speech/catalog
subagents/list workspaceFiles/list workspaceFiles/stat workspaceFiles/read workspaceFiles/readBytes
workspaceFiles/readAll workspaceFiles/readRelated officeKit/render officeToPdf/render
`)

var botReads = names(`
image markdown-image file-download file-text avatar avatar-library background-picture usage
usage-summary chat room-chat earlier exchange exchange-text group-rows group-search
group-relay-replies room-progress agent-chat bot-task-read browser-frame memory-view memory-history
diagnostics diagnostics-log models presets providers schedules folders folder-list notices hello
`)

var commands = names(`
$events/result agentBackends/call dsBot/call agentPresets/select agentTeams/setEnabled
claudeCodeMods/pressBand commands/execute connectorAccounts/cancel connectorAccounts/start
connectors/importServers connectors/removeServer connectors/saveServer connectors/setServerEnabled
cotTranslation/limits cotTranslation/translate credentials/set credentials/unset deviceHub/list
deviceHub/requestLogout directoryPicker/createDirectory fileUploads/upload goals/clear
goals/complete goals/create goals/edit goals/get goals/pause goals/resume job/kill
llm/discoverModels mcpManager/probe mcpManager/restart messageFeedback/delete messageFeedback/put
models/initializeDefaultModel pluginManager/installBundle pluginManager/setBundleEnabled
pluginManager/setPluginEnabled schedule/delete schedule/edit schedule/run schedule/update
session/canOpenWorkspacePath session/cancel session/create session/fork
session/initializeDefaultModel session/prompt session/rename session/selectModel session/updateQueue
session/workspacePathApplications sessionAutoResume/decide settings/mutate hostTerminal/capabilities
hostTerminal/close hostTerminal/create hostTerminal/environment hostTerminal/list
hostTerminal/rename hostTerminal/resize hostTerminal/write settings/replace settings/update
speech/cancelPreparation speech/configure speech/prepare speech/transcribe
subagents/interruptByParent subagents/interruptByUser subagents/prompt terminal/close
terminal/create terminal/environment terminal/list terminal/rename terminal/resize terminal/shells
terminal/write userQuestions/answer workspace/archiveSession workspace/create workspace/delete
workspace/initializeDefault workspace/insertBefore workspace/insertSessionBefore
workspace/pinSession workspace/rename workspace/unarchiveSession workspace/unpinSession
`)

// Host size rejection happens after dispatch. Only known reads may be issued again.
func canRepeat(endpoint string, args object) bool {
	if endpoint != "dsBot/call" {
		return reads[endpoint]
	}
	op := str(args["endpoint"])
	return botReads[op] && !(op == "memory-view" && obj(args["payload"])["regenerate"] == true)
}

func (s *Session) endpoint(method string) string {
	v := "v" + strings.TrimPrefix(s.version, "v")
	switch method {
	case "models/catalog", "models/initializeDefaultModel":
		if semver.Compare(v, "v0.2.3-alpha.4") < 0 {
			if method == "models/catalog" {
				return "session/modelCatalog"
			}
			return "session/initializeDefaultModel"
		}
	case "officeKit/render", "officeKit/generation":
		if semver.Compare(v, "v0.2.2-rc.2") < 0 {
			return "officeToPdf/" + strings.TrimPrefix(method, "officeKit/")
		}
	}
	return method
}
