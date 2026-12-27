import { api, unwrap } from "./client";

export interface ExportSections {
  users: boolean;
  tariffs: boolean;
  nodes: boolean;
  inbounds: boolean;
  settings: boolean;
}

export interface ExportBundle {
  version: number;
  exported_at: string;
  panel_version?: string;
  tariffs?: unknown[];
  nodes?: unknown[];
  inbounds?: unknown[];
  users?: unknown[];
  settings?: Record<string, string>;
}

export interface ImportSectionStats {
  created: number;
  updated: number;
  skipped: number;
}

export interface ImportDataResult {
  dry_run: boolean;
  tariffs: ImportSectionStats;
  nodes: ImportSectionStats;
  inbounds: ImportSectionStats;
  users: ImportSectionStats;
  settings: ImportSectionStats;
  warnings: string[];
}

export interface ImportDataRequest extends Partial<ExportSections> {
  bundle: ExportBundle;
  dry_run?: boolean;
  conflict?: "skip" | "overwrite";
}

type UntypedPost = (
  path: string,
  init: { body: unknown; signal?: AbortSignal },
) => Promise<{ data?: unknown; error?: unknown; response: Response }>;

export async function exportPanelData(sections: ExportSections): Promise<ExportBundle> {
  const post = api.POST as unknown as UntypedPost;
  return (await unwrap(post("/api/v1/data/export", { body: sections }))) as ExportBundle;
}

export async function importPanelData(req: ImportDataRequest): Promise<ImportDataResult> {
  const post = api.POST as unknown as UntypedPost;
  return (await unwrap(post("/api/v1/data/import", { body: req }))) as ImportDataResult;
}
