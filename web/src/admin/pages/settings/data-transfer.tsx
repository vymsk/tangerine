import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Download, Upload } from "lucide-react";
import { useRef, useState, type ChangeEvent } from "react";
import { errorText } from "../../../api/client";
import {
  exportPanelData,
  importPanelData,
  type ExportBundle,
  type ExportSections,
  type ImportDataResult,
  type ImportSectionStats,
} from "../../../api/data-transfer";
import { CardHead } from "../../../components/layout";
import { useToast } from "../../../components/toast";
import { Button } from "../../../components/ui";
import { t, type Key } from "../../../i18n";

const SECTION_KEYS: { key: keyof ExportSections; label: Key }[] = [
  { key: "users", label: "settings.dataTransfer.secUsers" },
  { key: "tariffs", label: "settings.dataTransfer.secTariffs" },
  { key: "nodes", label: "settings.dataTransfer.secNodes" },
  { key: "inbounds", label: "settings.dataTransfer.secInbounds" },
  { key: "settings", label: "settings.dataTransfer.secSettings" },
];

function downloadJson(bundle: ExportBundle) {
  const blob = new Blob([JSON.stringify(bundle, null, 2)], { type: "application/json;charset=utf-8" });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  const date = new Date().toISOString().slice(0, 10);
  a.href = url;
  a.download = `mikan-export-${date}.json`;
  document.body.appendChild(a);
  a.click();
  a.remove();
  URL.revokeObjectURL(url);
}

function isValidBundle(v: unknown): v is ExportBundle {
  return typeof v === "object" && v !== null && "version" in v && (v as { version: unknown }).version === 1;
}

export function DataTransferCard() {
  const toast = useToast();
  const qc = useQueryClient();
  const fileRef = useRef<HTMLInputElement>(null);

  const [sections, setSections] = useState<ExportSections>({
    users: true,
    tariffs: true,
    nodes: true,
    inbounds: true,
    settings: true,
  });

  const [fileName, setFileName] = useState("");
  const [bundle, setBundle] = useState<ExportBundle | null>(null);
  const [parseError, setParseError] = useState("");
  const [conflict, setConflict] = useState<"skip" | "overwrite">("skip");
  const [result, setResult] = useState<ImportDataResult | null>(null);

  const anySelected = Object.values(sections).some(Boolean);

  const exportMut = useMutation({
    mutationFn: () => exportPanelData(sections),
    onSuccess: (data) => {
      downloadJson(data);
      toast.ok(t("settings.dataTransfer.exported"));
    },
    onError: (e) => toast.error(errorText(e)),
  });

  const importMut = useMutation({
    mutationFn: (dryRun: boolean) => {
      if (!bundle) throw new Error("no bundle");
      return importPanelData({ bundle, dry_run: dryRun, conflict });
    },
    onSuccess: (res) => {
      setResult(res);
      if (res.dry_run) {
        toast.ok(t("settings.dataTransfer.previewDone"));
      } else {
        toast.ok(t("settings.dataTransfer.importDone"));
        void qc.invalidateQueries({ queryKey: ["users"] });
        void qc.invalidateQueries({ queryKey: ["tariffs"] });
        void qc.invalidateQueries({ queryKey: ["nodes"] });
        void qc.invalidateQueries({ queryKey: ["inbounds"] });
        void qc.invalidateQueries({ queryKey: ["settings"] });
      }
    },
    onError: (e) => toast.error(errorText(e)),
  });

  const onFileChange = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    setResult(null);
    setParseError("");
    if (!file) {
      setFileName("");
      setBundle(null);
      return;
    }
    try {
      const text = await file.text();
      const parsed: unknown = JSON.parse(text);
      if (!isValidBundle(parsed)) {
        setBundle(null);
        setFileName("");
        setParseError(t("settings.dataTransfer.invalidJson"));
        return;
      }
      setBundle(parsed);
      setFileName(file.name);
    } catch {
      setBundle(null);
      setFileName("");
      setParseError(t("settings.dataTransfer.invalidJson"));
    }
  };

  const toggleSection = (key: keyof ExportSections) => {
    setSections((prev) => ({ ...prev, [key]: !prev[key] }));
  };

  return (
    <section className="card glass reveal" style={{ "--i": 0 } as React.CSSProperties}>
      <CardHead title={t("settings.dataTransfer.title")} sub={t("settings.dataTransfer.sub")} />

      <div className="space-y-6">
        <div className="space-y-3">
          <div className="text-sm font-medium">{t("settings.dataTransfer.exportTitle")}</div>
          <div className="text-xs opacity-70">{t("settings.dataTransfer.selectSections")}</div>
          <div className="flex flex-wrap gap-3">
            {SECTION_KEYS.map(({ key, label }) => (
              <label key={key} className="inline-flex items-center gap-2 text-sm cursor-pointer select-none">
                <input type="checkbox" checked={sections[key]} onChange={() => toggleSection(key)} />
                <span>{t(label)}</span>
              </label>
            ))}
          </div>
          <div>
            <Button
              type="button"
              variant="primary"
              disabled={!anySelected || exportMut.isPending}
              onClick={() => exportMut.mutate()}
            >
              <Download size={15} />
              {exportMut.isPending ? t("settings.dataTransfer.exporting") : t("settings.dataTransfer.exportBtn")}
            </Button>
          </div>
        </div>

        <hr className="opacity-15" />

        <div className="space-y-3">
          <div className="text-sm font-medium">{t("settings.dataTransfer.importTitle")}</div>

          <div className="flex flex-wrap items-center gap-3">
            <input
              ref={fileRef}
              type="file"
              accept=".json,application/json"
              className="hidden"
              onChange={(e) => void onFileChange(e)}
            />
            <Button type="button" variant="ghost" onClick={() => fileRef.current?.click()}>
              <Upload size={15} />
              {t("settings.dataTransfer.chooseFile")}
            </Button>
            {fileName ? (
              <span className="text-xs opacity-80">{t("settings.dataTransfer.fileLoaded", { name: fileName })}</span>
            ) : null}
          </div>

          {parseError ? (
            <div className="banner err" role="alert">
              {parseError}
            </div>
          ) : null}

          {bundle ? (
            <div className="space-y-3">
              <div className="flex flex-wrap items-center gap-4 text-sm">
                <span className="opacity-75">{t("settings.dataTransfer.conflictLabel")}:</span>
                <label className="inline-flex items-center gap-1.5 cursor-pointer">
                  <input
                    type="radio"
                    name="dt-conflict"
                    checked={conflict === "skip"}
                    onChange={() => setConflict("skip")}
                  />
                  <span>{t("settings.dataTransfer.conflictSkip")}</span>
                </label>
                <label className="inline-flex items-center gap-1.5 cursor-pointer">
                  <input
                    type="radio"
                    name="dt-conflict"
                    checked={conflict === "overwrite"}
                    onChange={() => setConflict("overwrite")}
                  />
                  <span>{t("settings.dataTransfer.conflictOverwrite")}</span>
                </label>
              </div>

              <div className="flex flex-wrap gap-2">
                <Button
                  type="button"
                  variant="ghost"
                  disabled={importMut.isPending}
                  onClick={() => importMut.mutate(true)}
                >
                  {t("settings.dataTransfer.previewBtn")}
                </Button>
                <Button
                  type="button"
                  variant="primary"
                  disabled={importMut.isPending}
                  onClick={() => importMut.mutate(false)}
                >
                  {importMut.isPending ? t("settings.dataTransfer.importing") : t("settings.dataTransfer.importBtn")}
                </Button>
              </div>
            </div>
          ) : null}

          {result ? <ImportSummary result={result} /> : null}
        </div>
      </div>
    </section>
  );
}

function ImportSummary({ result }: { result: ImportDataResult }) {
  const rows: { label: Key; stats: ImportSectionStats }[] = [
    { label: "settings.dataTransfer.secTariffs", stats: result.tariffs },
    { label: "settings.dataTransfer.secNodes", stats: result.nodes },
    { label: "settings.dataTransfer.secInbounds", stats: result.inbounds },
    { label: "settings.dataTransfer.secUsers", stats: result.users },
    { label: "settings.dataTransfer.secSettings", stats: result.settings },
  ];
  return (
    <div className="space-y-2 rounded-xl border border-current/10 p-3 text-sm">
      <div className="font-medium">
        {result.dry_run ? t("settings.dataTransfer.previewDone") : t("settings.dataTransfer.importDone")}
      </div>
      <div className="grid gap-1 text-xs">
        {rows.map(({ label, stats }) => (
          <div key={label} className="flex justify-between gap-4">
            <span className="opacity-80">{t(label)}</span>
            <span>
              {stats.created} {t("settings.dataTransfer.created")} · {stats.updated} {t("settings.dataTransfer.updated")} ·{" "}
              {stats.skipped} {t("settings.dataTransfer.skipped")}
            </span>
          </div>
        ))}
      </div>
      {result.warnings.length > 0 ? (
        <div className="pt-2 text-xs opacity-80">
          <div className="font-medium">{t("settings.dataTransfer.warnings")}:</div>
          <ul className="list-disc pl-4">
            {result.warnings.map((w, i) => (
              <li key={i}>{w}</li>
            ))}
          </ul>
        </div>
      ) : null}
    </div>
  );
}
