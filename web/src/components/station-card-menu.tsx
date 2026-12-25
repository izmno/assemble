import { useRef } from "react";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";

export function StationCardMenu({
  name,
  actionsId,
  isFirst,
  isLast,
  onEdit,
  onMoveUp,
  onMoveDown,
  onRemove,
}: {
  name: string;
  actionsId: string;
  isFirst: boolean;
  isLast: boolean;
  onEdit: () => void;
  onMoveUp: () => void;
  onMoveDown: () => void;
  onRemove: () => void;
}) {
  const holdFocus = useRef(false);

  function choose(action: () => void) {
    holdFocus.current = true;
    action();
  }

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          type="button"
          id={actionsId}
          variant="ghost"
          size="icon"
          aria-label={`Actions for ${name}`}
        >
          <span aria-hidden="true">⋯</span>
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent
        align="end"
        className="min-w-44"
        onCloseAutoFocus={(event) => {
          if (!holdFocus.current) return;
          holdFocus.current = false;
          event.preventDefault();
        }}
      >
        <DropdownMenuItem onSelect={() => choose(onEdit)}>
          Edit
        </DropdownMenuItem>
        <DropdownMenuItem disabled={isFirst} onSelect={() => choose(onMoveUp)}>
          Move up
        </DropdownMenuItem>
        <DropdownMenuItem disabled={isLast} onSelect={() => choose(onMoveDown)}>
          Move down
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem
          variant="destructive"
          onSelect={() => choose(onRemove)}
        >
          Remove station
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
