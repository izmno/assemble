// Package lines stores the named assembly lines owned by the stations service.
// The first line is Main line. A name is trimmed, 1 to 64 Unicode code points,
// and unique ignoring case. At most 20 lines are stored. PATCH changes a
// line's name by id and leaves ids, order, and stations unchanged.
// CreateFrom stores a new line and copies the stations of a stored source
// line. The copy is stored completely or not at all.
package lines
