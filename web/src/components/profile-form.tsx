import { zodResolver } from "@hookform/resolvers/zod";
import { useForm } from "react-hook-form";
import { toast } from "sonner";
import { z } from "zod";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { ApiError } from "@/lib/api/errors";
import { useUpdateDisplayName } from "@/lib/api/me";
import type { User } from "@/lib/api/types";
import { formatDate } from "@/lib/format";

const profileSchema = z.object({
  displayName: z
    .string()
    .trim()
    .min(1, "Display name is required")
    .max(80, "Display name must be at most 80 characters"),
});

type ProfileValues = z.infer<typeof profileSchema>;

export function ProfileForm({ user }: { user: User }) {
  const update = useUpdateDisplayName();
  const form = useForm<ProfileValues>({
    resolver: zodResolver(profileSchema),
    defaultValues: { displayName: user.displayName },
    mode: "onSubmit",
    reValidateMode: "onChange",
  });
  const error = form.formState.errors.displayName;
  const errorId = "display-name-error";

  return (
    <Card>
      <CardHeader>
        <CardTitle>Profile</CardTitle>
        <CardDescription>
          This name is shown on the line and in reviews.
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-6">
        <dl className="grid gap-4 text-sm sm:grid-cols-2">
          <div>
            <dt className="text-muted-foreground">Email</dt>
            <dd className="mt-1 font-medium">{user.email}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">Joined</dt>
            <dd className="mt-1 font-medium">
              <time dateTime={user.createdAt}>
                {formatDate(user.createdAt)}
              </time>
            </dd>
          </div>
        </dl>
        <form
          className="flex max-w-md flex-col gap-3"
          onSubmit={form.handleSubmit((values) => {
            update.mutate(values.displayName, {
              onSuccess: (next) => {
                form.reset({ displayName: next.displayName });
                toast.success("Display name updated");
              },
              onError: (mutationError) => {
                if (
                  mutationError instanceof ApiError &&
                  mutationError.status === 401
                )
                  return;
                toast.error(
                  mutationError instanceof Error
                    ? mutationError.message
                    : "Could not update display name",
                );
              },
            });
          })}
        >
          <div className="flex flex-col gap-2">
            <Label htmlFor="displayName">Display name</Label>
            <Input
              id="displayName"
              autoComplete="name"
              aria-invalid={error ? true : undefined}
              aria-describedby={error ? errorId : undefined}
              {...form.register("displayName")}
            />
            {error?.message ? (
              <p id={errorId} role="alert" className="text-sm text-destructive">
                {error.message}
              </p>
            ) : null}
          </div>
          <div>
            <Button
              type="submit"
              disabled={!form.formState.isDirty || update.isPending}
            >
              {update.isPending ? "Saving…" : "Save"}
            </Button>
          </div>
        </form>
      </CardContent>
    </Card>
  );
}
