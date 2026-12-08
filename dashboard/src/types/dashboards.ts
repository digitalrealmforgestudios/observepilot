// Custom dashboards (internal/shared/contract/dashboards.go).

export type PanelType = "timeseries" | "stat" | "gauge" | "bar" | "table" | "pie" | "logs" | "traces" | "text";
export type TargetKind = "metrics" | "logs" | "logs_metric" | "traces";

export interface Target {
  kind: TargetKind;
  query: string;
  legend?: string;
  hidden?: boolean;
}

export interface Threshold {
  value: number;
  color: string;
}

export interface Panel {
  id: string;
  title: string;
  description?: string;
  type: PanelType;
  grid: { x: number; y: number; w: number; h: number };
  unit?: string;
  decimals?: number;
  min?: number;
  max?: number;
  thresholds?: Threshold[];
  stacked?: boolean;
  content?: string;
  targets?: Target[];
  options?: Record<string, unknown>;
}

export interface Variable {
  name: string;
  label?: string;
  type: "query" | "custom" | "constant" | "textbox" | "interval";
  query?: string;
  values?: string[];
  default?: string;
  multi?: boolean;
  include_all?: boolean;
}

export interface DashboardDefinition {
  time?: { from?: string };
  refresh?: string;
  variables?: Variable[];
  panels: Panel[];
}

export interface Dashboard {
  id: string;
  uid: string;
  project_id?: string;
  title: string;
  description?: string;
  tags?: string[];
  definition: DashboardDefinition;
  version: number;
  created_by?: string;
  updated_by?: string;
  created_at: string;
  updated_at: string;
}

export interface SavedQuery {
  id: string;
  project_id?: string;
  name: string;
  description?: string;
  kind: "metrics" | "logs" | "traces";
  query: string;
  created_by?: string;
  created_at: string;
}

export interface ImportReport {
  dashboard: Dashboard;
  panels: number;
  warnings?: string[];
}
