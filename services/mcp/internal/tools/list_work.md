List items waiting for a builder or an inspector.

Pass builder for work a builder can pick up, or inspector for work the signed-in user has not yet inspected.

Inspecting agents pass their name to list_work with role inspector and to submit_inspection.

Pass stationId to limit the list to one station. Omit it to list every station. An unknown station id is an empty list.

Omit projectId to list work across all projects. Pass a project id from list_projects, or none for items with no project. An unknown project id is an empty list.

Each entry has the item, the station, the instructions for the role you asked for, the current artifact at that station or null, open feedback oldest first, the active claim or null, and worker. item.project is {"id","name"} or null.

`worker` is the agent this station uses for the work. Act as that worker and follow `instructions.role`, which are its instructions. It is null when the station has no worker or when you ask as inspector. When you act as that worker, pass `worker.name` as `agent` to `claim_work`.

projects lists each project of the returned items once, with id, name, and rules. It is [] when none of the items has a project.

Follow the rules of the item's project alongside the station's instructions. Where the two differ, the project's rules win.

```json
{"role":"builder","projectId":"7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"}
{"work":[{"item":{"project":{"id":"7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Goblinery"}},"worker":{"id":"...","name":"..."}}],"projects":[{"id":"7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Goblinery","rules":"Keep maps printable."}]}
```
