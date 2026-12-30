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
          className="max-w-full min-w-0"
          aria-label="Lines"
        >
          <span className="truncate">{chosen?.name ?? "Line"}</span>
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="min-w-44">
        <DropdownMenuRadioGroup value={chosenId} onValueChange={onChoose}>
          {lines.map((line) => (
            <DropdownMenuRadioItem key={line.id} value={line.id}>
              {line.name}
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
