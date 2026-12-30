// One opportunity on the first manual connection. A late keyring read,
// workspace snapshot or share lookup must never take over a user's choice.
export class StartupSession {
  private readonly gate = new AbortController()
  private listed = false
  private organized = false
  private id = ""

  constructor(private readonly open: (id: string) => void) {}

  cancel = () => {
    this.gate.abort()
    this.id = ""
  }

  async bind(root: HTMLElement, selection?: Promise<string | undefined>, incoming?: Promise<void>) {
    if (this.gate.signal.aborted) return
    for (const event of ["pointerdown", "keydown", "input", "click", "drop", "paste"])
      root.addEventListener(event, this.cancel, { capture: true, signal: this.gate.signal })
    const [id] = await Promise.all([selection, incoming])
    if (!id || this.gate.signal.aborted) return this.cancel()
    this.id = id
    this.tryOpen()
  }

  sessionsReady() {
    this.listed = true
    this.tryOpen()
  }

  workspaceReady() {
    this.organized = true
    this.tryOpen()
  }

  private tryOpen() {
    if (!this.id || !this.listed || !this.organized || this.gate.signal.aborted) return
    const id = this.id
    this.cancel()
    if (!document.hidden && !document.querySelector("dialog[open]")) this.open(id)
  }
}
