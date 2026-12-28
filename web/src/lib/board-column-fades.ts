export type ColumnFades = {
  top: boolean;
  bottom: boolean;
};

const edge = 1;

// Fades mark leftover cards above or below the visible card list.
export function columnFades(
  scrollTop: number,
  clientHeight: number,
  scrollHeight: number,
): ColumnFades {
  const overflow = scrollHeight - clientHeight > edge;
  if (!overflow) return { top: false, bottom: false };
  return {
    top: scrollTop > edge,
    bottom: scrollTop + clientHeight < scrollHeight - edge,
  };
}
