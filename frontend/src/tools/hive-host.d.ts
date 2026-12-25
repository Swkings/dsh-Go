// Use the host's merge rules for concurrent task changes and removed seats.
declare module "*/agent-host/lib/hive/room.js" {
  type Seat = { id: string; name?: string; label: string; agent: string }
  type Task = {
    id: string
    title: string
    who?: string
    result?: string
    question?: string
    state: "open" | "doing" | "need" | "done"
    others: { who: string; result: string }[]
  }
  type Entry = { id: string; by: string; time: number; say?: string; trouble?: string; to?: string[] }
  export class RoomLog {
    constructor(node: string)
    know(entry: Entry): boolean
    all(): Entry[]
    seats(): Map<string, Seat>
    board(): Map<string, Task>
    get paused(): boolean
    get deleted(): boolean
  }
}
