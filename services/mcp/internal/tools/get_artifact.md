Read one artifact version, including its content and inspections.

Pass stationId to name the station, or omit it to use the item's current station. Pass version to name a version at that station, or omit it to read the version whose status is current. A named version is returned as stored, including when its status is superseded or outdated.

An item in the Inbox has no current station. Omitting stationId for it is not_found. A missing item, station, or version is not_found.
