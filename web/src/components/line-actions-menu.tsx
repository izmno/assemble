import { useRef } from "react";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";

export function LineActionsMenu({
  onRename,
  onAdd,
}: {
  onRename: () => void;
  onAdd: () => void;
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
          id="line-actions"
          variant="ghost"
          size="icon"
          aria-label="Line actions"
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
        <DropdownMenuItem onSelect={() => choose(onRename)}>
          Rename this line
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => choose(onAdd)}>
          Add a line
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
