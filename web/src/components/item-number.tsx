export const fallbackItemTabTitle = "Item · Assemble";

export function itemNumberText(
  number: number | null | undefined,
): string | null {
  if (
    typeof number !== "number" ||
    !Number.isSafeInteger(number) ||
    number < 1
  ) {
    return null;
  }
  return `#${number}`;
}

export function itemHeadingText(
  number: number | null | undefined,
  title: string,
): string {
  const formatted = itemNumberText(number);
  return formatted ? `${formatted} ${title}` : title;
}

export function itemTabTitle(
  number: number | null | undefined,
  title: string,
): string {
  return `${itemHeadingText(number, title)} · Assemble`;
}

export function ItemNumber({ number }: { number: number | null | undefined }) {
  const text = itemNumberText(number);
  if (!text) return null;
  return (
    <>
      <span className="text-muted-foreground">{text}</span>{" "}
    </>
  );
}
