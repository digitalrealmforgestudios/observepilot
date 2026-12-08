// Dashboard template variables: value resolution and query interpolation
// ($var, ${var}, [[var]], $__rate_interval, $__interval, $__range).

import type { Variable } from "@/types/dashboards";

export const ALL = "$__all";

export type VarValues = Record<string, string[]>;

/** Parses label_values(metric{…}, label) or label_values(label). */
export function parseLabelValues(q: string): { label: string; match?: string } | undefined {
  const m = q.trim().match(/^label_values\(\s*(?:(.+?)\s*,\s*)?([a-zA-Z_][a-zA-Z0-9_]*)\s*\)$/);
  if (!m) return undefined;
  return { label: m[2], match: m[1] };
}

function escapeRegex(s: string): string {
  return s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

/** Renders the value of a variable for substitution. */
function render(v: Variable, values: string[] | undefined, options: string[]): string {
  let vals = values ?? [];
  if (vals.includes(ALL)) {
    if (!options.length) return ".*";
    vals = options;
  }
  if (vals.length === 0) return v.multi || v.include_all ? ".*" : "";
  if (vals.length === 1 && !(v.multi || v.include_all)) return vals[0];
  if (vals.length === 1) return escapeRegex(vals[0]);
  return `(${vals.map(escapeRegex).join("|")})`;
}

export function interpolate(
  query: string,
  variables: Variable[],
  values: VarValues,
  options: Record<string, string[]>,
  rangeSeconds: number,
  rateWindow: string,
): string {
  const step = Math.max(15, Math.round(rangeSeconds / 300));
  let out = query
    .replace(/\$__rate_interval|\$\{__rate_interval\}/g, rateWindow)
    .replace(/\$__interval|\$\{__interval\}/g, `${step}s`)
    .replace(/\$__range_s/g, String(rangeSeconds))
    .replace(/\$__range|\$\{__range\}/g, `${rangeSeconds}s`);
  // Longest names first so $host_name does not match $host.
  for (const v of [...variables].sort((a, b) => b.name.length - a.name.length)) {
    const val = v.type === "constant" ? v.default ?? "" : render(v, values[v.name], options[v.name] ?? []);
    out = out
      .split("${" + v.name + "}")
      .join(val)
      .split(`[[${v.name}]]`)
      .join(val)
      .replace(new RegExp(`\\$${v.name}(?![A-Za-z0-9_])`, "g"), () => val);
  }
  return out;
}

/** Initial values from defaults. */
export function initialValues(vars: Variable[]): VarValues {
  const out: VarValues = {};
  for (const v of vars) {
    if (v.default) out[v.name] = v.multi ? v.default.split(",") : [v.default];
    else if (v.include_all) out[v.name] = [ALL];
    else if (v.values?.length) out[v.name] = [v.values[0]];
    else out[v.name] = [];
  }
  return out;
}

/** Legend template "{{host_name}} – {{mountpoint}}". */
export function formatLegend(tpl: string | undefined, labels: Record<string, string>): string | undefined {
  if (!tpl) return undefined;
  return tpl.replace(/\{\{\s*([A-Za-z0-9_]+)\s*\}\}/g, (_, k: string) => labels[k] ?? "");
}
