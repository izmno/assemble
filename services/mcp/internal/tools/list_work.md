List items waiting for a builder or an inspector.

You choose the role. Pass builder for work a builder can pick up, or inspector for work the signed-in user has not yet inspected. How the user signed in does not choose the role.

Pass stationId to limit the list to one station. Omit it to list every station. An unknown station id is an empty list.

Each entry has the item, the station, the instructions for the role you asked for, the current artifact at that station or null, open feedback oldest first, and the active claim or null.
