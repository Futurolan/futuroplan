export interface Operation {
  id: number
  at: string
  username: string
  label: string
  undone: boolean
  canUndo: boolean
}
