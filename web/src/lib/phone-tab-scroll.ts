import type { ItemPhoneTab } from "@/components/item-phone-tabs";

const phoneTabScroll = new Map<string, Record<ItemPhoneTab, number>>();

export function phoneScrollFor(itemId: string) {
  const current = phoneTabScroll.get(itemId);
  if (current) return current;
  const next = { document: 0, conversation: 0, details: 0 };
  phoneTabScroll.set(itemId, next);
  return next;
}

export function resetPhoneTabScroll() {
  phoneTabScroll.clear();
}
