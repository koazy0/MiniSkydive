// SPDX-License-Identifier: Apache-2.0
// Go port of the time-window resolution in context/history_store.py. See NOTICE.
package agent

import (
	"regexp"
	"strings"
	"time"
)

var dated = regexp.MustCompile(`^(\d{4}-\d\d-\d\d[ T]\d\d?:\d\d(?::\d\d)?)\s+(\d{4}-\d\d-\d\d[ T]\d\d?:\d\d(?::\d\d)?)(?:\s+(.+))?$`)

func dateAndClock(s string, zone *time.Location, end bool) (time.Time, error) {
	layout := "2006-01-02 15:04"
	unit := time.Minute
	if strings.Count(s, ":") == 2 {
		layout += ":05"
		unit = time.Second
	}
	d, err := time.ParseInLocation(layout, strings.Replace(s, "T", " ", 1), zone)
	if end {
		d = d.Add(unit - time.Nanosecond)
	}
	return d, err
}
func withDay(day, t time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), day.Location())
}

// Resolve against recorded timestamps. A clock range may match a much older
// date or span midnight. Select the newest window containing any event in O(n).
func (q Query) resolve(list []Record) Query {
	if (q.last == 0 && !q.wall) || len(list) == 0 {
		return q
	}
	latest := list[0].At
	for _, r := range list {
		if r.At.After(latest) {
			latest = r.At
		}
	}
	if q.last > 0 {
		q.From = latest.Add(-q.last)
		q.Until = latest
		return q
	}
	zone := q.From.Location()
	latest = latest.In(zone)
	a, b := q.From, q.Until
	q.From = withDay(latest, a)
	if q.From.After(latest) {
		q.From = q.From.AddDate(0, 0, -1)
	}
	q.Until = latest
	if b.IsZero() {
		return q
	}
	cross := withDay(latest, a).After(withDay(latest, b))
	var best time.Time
	for _, r := range list {
		at := r.At.In(zone)
		start, end := withDay(at, a), withDay(at, b)
		if cross {
			if at.Before(start) {
				start = start.AddDate(0, 0, -1)
			} else {
				end = end.AddDate(0, 0, 1)
			}
		}
		if !at.Before(start) && !at.After(end) && start.After(best) {
			best = start
			q.From = start
			q.Until = end
			if end.After(latest) {
				q.Until = latest
			}
		}
	}
	if best.IsZero() {
		q.Until = withDay(q.From, b)
		if cross {
			q.Until = q.Until.AddDate(0, 0, 1)
		}
		if q.Until.After(latest) {
			q.Until = latest
		}
	}
	return q
}
