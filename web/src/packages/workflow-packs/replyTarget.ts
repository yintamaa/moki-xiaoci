type Conversation = { id: string; title: string; source: string; can_send: boolean };
export type ReplyTarget = { label: string; writable: boolean };

// Use only the original recipient. Display metadata is not an authorization.
export async function replyTarget(original: string | undefined, current: string | undefined,
  lookup: (id: string) => Promise<Conversation>): Promise<ReplyTarget | null> {
  if (!original?.trim() || original !== current) return null;
  const found = await lookup(original);
  if (found?.id !== original || !found.title?.trim() || !found.source?.trim()) return null;
  return { label: found.title + " · " + found.source, writable: found.can_send === true };
}
