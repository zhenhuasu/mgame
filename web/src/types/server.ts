export interface Gate {
  id: string
  server_id: string
  addr: string
  url: string
  protocol: string
  path?: string
}

export interface GameServer {
  server_id: string
  name: string
  status: string
  recommended: boolean
  open_at?: string
  gates: Gate[]
}
