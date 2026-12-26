import { type RefObject, useEffect } from "react";
import { ItemEditForm } from "@/components/item-edit-form";
import { ItemHistory } from "@/components/item-history";
import { ItemLinks } from "@/components/item-links";
import { HeaderProjectLabel } from "@/components/item-project-label";
import { ItemProperties } from "@/components/item-properties";
import { MarkdownView } from "@/components/markdown-view";
import { PartError } from "@/components/part-error";
import { Button } from "@/components/ui/button";
import { useCachedItem } from "@/lib/api/artifacts";
import type { Item } from "@/lib/api/types";
import { formatLastSaved } from "@/lib/format";
import { siteName } from "@/lib/source-site";

export function ItemDetails({
  item,
  editing,
  onEdit,
  onCloseEdit,
  formRef,
}: {
  item: Item;
  editing: boolean;
  onEdit: () => void;
  onCloseEdit: () => void;
  formRef: RefObject<HTMLDivElement | null>;
}) {
  const descriptionId = `description-${item.id}`;
  const factsId = `facts-${item.id}`;
  const itemQuery = useCachedItem(item.id);
  const source = item.source ? siteName(item.source) : null;

  useEffect(() => {
    if (!editing) return;
    const node = formRef.current;
    if (node && typeof node.scrollIntoView === "function") {
      node.scrollIntoView();
    }
  }, [editing, formRef]);

  return (
    <div className="flex flex-col gap-6">
      <section aria-labelledby={descriptionId} className="flex flex-col gap-3">
        <div className="flex items-center justify-between gap-3">
          <h2 id={descriptionId} className="text-lg font-medium tracking-tight">
            Description
          </h2>
          {editing ? null : (
            <Button type="button" variant="outline" onClick={onEdit}>
              Edit
            </Button>
          )}
        </div>
        {editing ? (
          <div ref={formRef}>
            <ItemEditForm item={item} onClose={onCloseEdit} />
          </div>
        ) : item.description ? (
          <MarkdownView source={item.description} />
        ) : (
          <p className="text-sm text-muted-foreground">No description</p>
        )}
      </section>
      <section aria-labelledby={factsId} className="flex flex-col gap-3">
        <h2 id={factsId} className="text-lg font-medium tracking-tight">
          Facts
        </h2>
        {itemQuery.isError && itemQuery.data == null ? (
          <PartError
            message="Could not load the properties."
            retryLabel="Retry properties"
            onRetry={() => void itemQuery.refetch()}
          />
        ) : (
          <ItemProperties item={item} />
        )}
        <HeaderProjectLabel item={item} />
        {item.source && source ? (
          <p className="text-sm">
            Source:{" "}
            <a
              href={item.source}
              target="_blank"
              rel="noopener noreferrer"
              className="text-primary underline-offset-4 hover:underline"
            >
              {source}
            </a>
          </p>
        ) : null}
        <p className="text-sm text-muted-foreground">
          Created{" "}
          <time dateTime={item.createdAt}>
            {formatLastSaved(item.createdAt)}
          </time>
          {`, ${item.createdBy}`}
        </p>
      </section>
      <ItemLinks item={item} />
      <ItemHistory item={item} />
    </div>
  );
}
