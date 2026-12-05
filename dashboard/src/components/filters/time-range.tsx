// Global time range filter (Grafana-style quick ranges). The picker lives in
// the top bar; ranges and helpers are re-exported here for feature code.
export { TimePicker } from "@/components/layouts/app-shell";
export { TIME_RANGES, REFRESH_INTERVALS, rangeToSeconds, rateWindowFor, useTimeRange } from "@/lib/ui-state";
