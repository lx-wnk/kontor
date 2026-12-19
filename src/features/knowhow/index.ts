// KnowHowView loads lazily from App.vue; this barrel stays free of it so importing note references never pulls the view.
export type { NoteRef, NoteRefsResponse, VaultNote } from './noteRefs'
export { fetchNote, fetchNoteRefs, useNoteRefs } from './noteRefs'
