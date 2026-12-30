import { api } from "../api"
import { mobileEngine } from "./mobile"
import { team } from "./team"
import { pair } from "./pair"
import { pairedAgents, pairedHive } from "./pairedAgents"
import { porch } from "./porch"
import { companion } from "./companion"
import { bots } from "./bots"
import { logins } from "./logins"
import { System } from "@wailsio/runtime"
import { plugins, mcp, skills } from "./extensions"
import { tavern } from "./tavern"
import { modelSettings } from "./models"
import { profile } from "./profile"
import { runtimeSettings } from "./runtimeSettings"
import { remoteAccount } from "./remoteAccount"
import { cloudAccount } from "./cloudAccount"
import { backups } from "./backup"
import { speech } from "./speech"
import { pluginMarket } from "./pluginMarket"
import { community } from "./community"
import { guide } from "./guide"
import { forum } from "./forum"
import { replay } from "./replay"
import { workshop } from "./workshop"
import { terminal } from "./terminal"
import { tasks, schedules } from "./tasks"
import { workspaces, files } from "./workspace"
import type { Tool } from "../shell"
import { desktopSettings } from "./desktopSettings"
import { computer, devices } from "./computer"
import { ssh } from "./ssh"
import { agents } from "./agents"
import { hive } from "./hive"
import "./tools.css"

const common = [
  pair,
  cloudAccount,
  backups,
  speech,
  workshop,
  community,
  guide,
  forum,
  replay,
  files,
  terminal,
  team,
  tasks,
  schedules,
  modelSettings,
  runtimeSettings,
  profile,
  plugins,
  pluginMarket,
  mcp,
  skills,
  companion,
  porch,
  bots,
  logins,
  pairedAgents,
  pairedHive,
]
const ohos = import.meta.env.MODE === "ohos"
export const tools: Tool[] = ohos
  ? [
      pair,
      ssh,
      speech,
      cloudAccount,
      backups,
      pairedAgents,
      pairedHive,
      workspaces,
      files,
      replay,
      terminal,
      team,
      tasks,
      schedules,
      modelSettings,
      runtimeSettings,
      profile,
      plugins,
      pluginMarket,
      mcp,
      skills,
      companion,
      tavern,
      guide,
    ]
  : System.IsMobile()
    ? [workspaces, tavern, ssh, ...common]
    : [agents, workspaces, computer, desktopSettings, hive, tavern, devices, ssh, remoteAccount, ...common]

if (System.IsMobile() && (await api.hasMobileEngine())) tools.unshift(mobileEngine)
