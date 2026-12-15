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

export function ItemNumber({ number }: { number: number | null | undefined }) {
  const text = itemNumberText(number);
  if (!text) return null;
  return (
    <>
      <span className="text-muted-foreground">{text}</span>{" "}
    </>
  );
}
