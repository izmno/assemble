List items waiting for a builder or an inspector.

You choose the role. Pass builder for work a builder can pick up, or inspector for work the signed-in user has not yet inspected. How the user signed in does not choose the role.

Pass stationId to limit the list to one station. Omit it to list every station. An unknown station id is an empty list.

Omit projectId to list work across all projects. Pass a project id from list_projects, or none for items with no project. An unknown project id is an empty list.

Each entry has the item, the station, the instructions for the role you asked for, the current artifact at that station or null, open feedback oldest first, and the active claim or null. item.project is {"id","name"} or null.

projects lists each project of the returned items once, with id, name, and rules. It is [] when none of the items has a project.

Follow the rules of the item's project alongside the station's instructions. Where the two differ, the project's rules win.

```json
{"role":"builder","projectId":"7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"}
{"work":[{"item":{"project":{"id":"7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Goblinery"}}}],"projects":[{"id":"7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Goblinery","rules":"Keep maps printable."}]}
```
