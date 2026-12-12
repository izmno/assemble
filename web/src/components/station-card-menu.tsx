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
  onMoveLeft,
  onMoveRight,
  onRemove,
}: {
  name: string;
  actionsId: string;
  isFirst: boolean;
  isLast: boolean;
  onEdit: () => void;
  onMoveLeft: () => void;
  onMoveRight: () => void;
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
        <DropdownMenuItem
          disabled={isFirst}
          onSelect={() => choose(onMoveLeft)}
        >
          Move left
        </DropdownMenuItem>
        <DropdownMenuItem
          disabled={isLast}
          onSelect={() => choose(onMoveRight)}
        >
          Move right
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
