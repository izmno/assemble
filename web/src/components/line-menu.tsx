import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import type { Line } from "@/lib/api/types";

export function LineMenu({
  lines,
  chosenId,
  onChoose,
}: {
  lines: Line[];
  chosenId: string;
  onChoose: (lineId: string) => void;
}) {
  const chosen = lines.find((line) => line.id === chosenId);
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          type="button"
          variant="outline"
          className="h-auto max-w-full min-w-0 shrink whitespace-normal"
          aria-label="Lines"
        >
          <span className="min-w-0 break-words [overflow-wrap:anywhere]">
            {chosen?.name ?? "Line"}
          </span>
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent
        align="start"
        className="min-w-44 max-w-[min(24rem,calc(100vw-2rem))]"
      >
        <DropdownMenuRadioGroup value={chosenId} onValueChange={onChoose}>
          {lines.map((line) => (
            <DropdownMenuRadioItem
              key={line.id}
              value={line.id}
              className="w-full min-w-0 items-start whitespace-normal"
            >
              <span className="min-w-0 flex-1 break-words [overflow-wrap:anywhere]">
                {line.name}
              </span>
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

export function UnknownLineNotice({
  firstLineName,
  onOpenFirst,
}: {
  firstLineName: string;
  onOpenFirst: () => void;
}) {
  return (
    <div className="flex flex-col gap-3">
      <h1 className="text-2xl font-medium tracking-tight">Line</h1>
      <div className="flex flex-wrap items-center gap-3">
        <p role="alert" className="text-sm text-destructive">
          This line does not exist
        </p>
        <Button type="button" variant="outline" size="sm" onClick={onOpenFirst}>
          Open {firstLineName}
        </Button>
      </div>
    </div>
  );
}
