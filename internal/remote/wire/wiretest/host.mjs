// The test gateway and descriptors stay on loopback. No global Host daemon,
// user config, external ICE servers, or credential arguments.
import { readFileSync } from 'node:fs'
import { HostTunnel } from '../../../../runtime/agent-host/lib/remote/host-tunnel.js'
import { AgentHub } from '../../../../runtime/agent-host/lib/agents/hub.js'

const cfg = JSON.parse(readFileSync(0, 'utf8'))
const tunnel = new HostTunnel({
  api: {
    serverUrl: cfg.url,
    discoverHostGateway: async () => cfg.url,
    getDeviceDescriptor: async () => (await fetch(cfg.url + '/fixture/descriptor')).json(),
    getTurnCredentials: async () => [],
  },
  deviceId: cfg.deviceId,
  key: { privateKey: Buffer.from(cfg.key, 'base64') },
  getAccessToken: async () => cfg.access,
  hub: new AgentHub({ dataRoot: process.cwd(), peers: [] }),
  gateway: { id: 'wiretest' },
  dsh: {
    endpoint: async () => cfg.base ? { port: Number(new URL(cfg.base).port), token: cfg.token } : undefined,
    status: async () => ({ version: '0.3.0' }),
  },
  version: '0.6.12',
})
tunnel.start()
