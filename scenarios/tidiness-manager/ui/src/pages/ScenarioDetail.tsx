import { useParams, useNavigate } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowUpDown, Play, FileText, AlertTriangle, Eye, Sparkles, Info, Terminal } from "lucide-react";
import { useState } from "react";
import { fetchScenarioDetail, lightScan, type ScanResult } from "../lib/api";
import { useToastActions } from "@vrooli/react-component-library/ToastManager/1";
import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";
import { PageBackLink } from "../components/layout/PageBackLink";
import { Card, CardContent, CardHeader, CardTitle, CardDescription } from "@vrooli/react-component-library/Card/1";
import { Badge } from "@vrooli/react-component-library/Badge/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Spinner } from "@vrooli/react-component-library/Spinner/1";
import { Alert } from "@vrooli/react-component-library/Alert/1";
import { cn } from "../lib/utils";
import { LanguageMetrics } from "../components/LanguageMetrics";

type SortField = "path" | "lines" | "totalIssues" | "visit_count";

export default function ScenarioDetail() {
  const { scenarioName } = useParams<{ scenarioName: string }>();
  const navigate = useNavigate();
  const toast = useToastActions();
  const queryClient = useQueryClient();
  const [sortField, setSortField] = useState<SortField>("totalIssues");
  const [sortDirection, setSortDirection] = useState<"asc" | "desc">("desc");
  const [lightScanResult, setLightScanResult] = useState<ScanResult | null>(null);
  const [lightScanError, setLightScanError] = useState<string | null>(null);
  const [isScanning, setIsScanning] = useState(false);

  const { data, isLoading, error } = useQuery({
    queryKey: ["scenario-detail", scenarioName],
    queryFn: () => {
      if (!scenarioName) {
        throw new Error("Scenario name is required");
      }
      return fetchScenarioDetail(scenarioName);
    },
    enabled: !!scenarioName,
  });

  const handleSort = (field: SortField) => {
    if (sortField === field) {
      setSortDirection(sortDirection === "asc" ? "desc" : "asc");
    } else {
      setSortField(field);
      setSortDirection("desc");
    }
  };

  const handleLightScan = async () => {
    if (!scenarioName || isScanning) return;
    setIsScanning(true);
    setLightScanError(null);
    try {
      const result = await lightScan(scenarioName, 120);
      setLightScanResult(result);
      await queryClient.invalidateQueries({ queryKey: ["scenario-detail", scenarioName] });
      const scope = result.incremental ? "changed" : "scanned";
      toast.push({ title: `Light scan completed: ${result.total_files} ${scope} files and ${result.total_lines.toLocaleString()} ${result.incremental ? "changed-file " : ""}lines.`, tone: "success" });
    } catch (error) {
      const message = error instanceof Error ? error.message : String(error);
      setLightScanError(message);
      toast.push({ title: `Light scan failed: ${message}`, tone: "error" });
    } finally {
      setIsScanning(false);
    }
  };

  const filesWithTotals = (data?.files || []).map((file) => ({
    ...file,
    totalIssues: file.totalIssues ?? ((file.lint_issues ?? 0) + (file.type_issues ?? 0) + (file.ai_issues ?? 0)),
  }));

  const sortedFiles = [...filesWithTotals].sort((a, b) => {
    const multiplier = sortDirection === "asc" ? 1 : -1;

    if (sortField === "path") {
      return multiplier * a.path.localeCompare(b.path);
    }
    return multiplier * (a[sortField] - b[sortField]);
  });

  if (error) {
    return (
      <div>
        <PageHeader title="Scenario Detail" eyebrow={<PageBackLink to="/" />} />
        <Alert tone="danger" title="Failed to load scenario" description={(error as Error).message} />
      </div>
    );
  }

  if (isLoading) {
    return (
      <div>
        <PageHeader title="Loading..." eyebrow={<PageBackLink to="/" />} />
        <div className="flex items-center justify-center p-12">
          <Spinner className="!h-12 !w-12" />
        </div>
      </div>
    );
  }

  const stats = data?.stats;
  const totalIssues = (stats?.light_issues || 0) + (stats?.ai_issues || 0);

  return (
    <div>
      <PageHeader
        title={scenarioName || "Scenario"}
        description={`Code tidiness overview for ${scenarioName}`}
        eyebrow={<PageBackLink to="/" />}
        actions={
          <div className="flex gap-2 flex-wrap">
            <Button
              variant="outline"
              size="sm"
              onClick={() => navigate(`/scenario/${scenarioName}/issues`)}
              title="View all issues with filters for status, category, and severity. Mark issues as resolved or ignored."
              className="flex-1 sm:flex-none"
            >
              <Eye className="h-4 w-4 sm:mr-2" />
              <span className="hidden sm:inline">View All Issues</span>
              <span className="sm:hidden ml-2">Issues</span>
            </Button>
            <Button
              variant="primary"
              size="sm"
              onClick={handleLightScan}
              disabled={isScanning}
              data-testid="run-light-scan-button"
              title="Run the Light Scan and show current language metrics."
              className="flex-1 sm:flex-none"
            >
              {isScanning ? <Spinner className="!h-4 !w-4 sm:mr-2" /> : <Play className="h-4 w-4 sm:mr-2" />}
              <span className="hidden sm:inline">{isScanning ? "Scanning…" : "Run Light Scan"}</span>
              <span className="sm:hidden ml-2">{isScanning ? "Scanning…" : "Scan"}</span>
            </Button>
          </div>
        }
      />

      {/* Summary Cards */}
      <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-4 mb-6">
        <Card data-testid="total-files-card">
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle as="h3" className="text-sm font-medium">Total Files</CardTitle>
            <FileText className="h-4 w-4 text-slate-400" aria-hidden="true" />
          </CardHeader>
          <CardContent>
            <div className="text-2xl font-bold" aria-label={`${stats?.total_files || 0} total files with ${(stats?.total_lines || 0).toLocaleString()} lines`}>{stats?.total_files || 0}</div>
            <p className="text-xs text-slate-400 mt-1">{(stats?.total_lines || 0).toLocaleString()} total lines</p>
          </CardContent>
        </Card>

        <Card data-testid="total-issues-card">
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle as="h3" className="text-sm font-medium">Total Issues</CardTitle>
            <AlertTriangle className="h-4 w-4 text-yellow-500" aria-hidden="true" />
          </CardHeader>
          <CardContent>
            <div className="text-2xl font-bold" aria-label={`${totalIssues} total issues: ${stats?.light_issues || 0} light and ${stats?.ai_issues || 0} AI`}>{totalIssues}</div>
            <p className="text-xs text-slate-400 mt-1">
              {stats?.light_issues || 0} light · {stats?.ai_issues || 0} AI
            </p>
          </CardContent>
        </Card>

        <Card data-testid="long-files-card">
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle as="h3" className="text-sm font-medium">Long Files</CardTitle>
            <AlertTriangle className="h-4 w-4 text-red-500" aria-hidden="true" />
          </CardHeader>
          <CardContent>
            <div className="text-2xl font-bold" aria-label={`${stats?.long_files || 0} files exceeding length threshold`}>{stats?.long_files || 0}</div>
            <p className="text-xs text-slate-400 mt-1">Exceeding threshold</p>
          </CardContent>
        </Card>

        <Card data-testid="visit-coverage-card">
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle as="h3" className="text-sm font-medium flex items-center gap-1 group cursor-help" title="Percentage of files analyzed by visited-tracker campaigns. Higher coverage ensures comprehensive tidiness analysis without redundant work.">
              Visit Coverage
              <Info className="h-3 w-3 text-slate-500 group-hover:text-slate-300 transition-colors" aria-label="Info: Visit coverage explanation" />
            </CardTitle>
            <Sparkles className="h-4 w-4 text-blue-500" aria-hidden="true" />
          </CardHeader>
          <CardContent>
            <div className="text-2xl font-bold" aria-label={`${stats?.visit_percent || 0}% of files analyzed by campaigns`}>{stats?.visit_percent || 0}%</div>
            <p className="text-xs text-slate-400 mt-1">Files analyzed</p>
          </CardContent>
        </Card>
      </div>

      {lightScanError && (
        <Alert tone="danger" title="Light scan failed" description={lightScanError} className="mb-6" />
      )}

      {lightScanResult && (
        <section className="mb-6 space-y-4" data-testid="light-scan-results">
          <Card>
            <CardHeader>
              <CardTitle as="h2">Latest Light Scan</CardTitle>
              <CardDescription>
                {lightScanResult.total_files} {lightScanResult.incremental ? "changed files" : "files scanned"} · {lightScanResult.total_lines.toLocaleString()} {lightScanResult.incremental ? "changed-file lines" : "lines"} · {lightScanResult.duration_ms} ms
              </CardDescription>
            </CardHeader>
            <CardContent className="grid gap-3 sm:grid-cols-3">
              <div><span className="text-slate-400">Lint issues</span><div className="font-semibold">{lightScanResult.lint_issues}</div></div>
              <div><span className="text-slate-400">Type issues</span><div className="font-semibold">{lightScanResult.type_issues}</div></div>
              <div><span className="text-slate-400">Long files</span><div className="font-semibold">{lightScanResult.long_files_count}</div></div>
            </CardContent>
          </Card>
          <LanguageMetrics metrics={lightScanResult.language_metrics ?? {}} />
        </section>
      )}

      {/* Files Table */}
      <Card>
        <CardHeader>
          <div className="flex items-start justify-between gap-4">
            <div className="flex-1">
              <CardTitle as="h2">Files</CardTitle>
              <CardDescription>
                Detailed file metrics and issue counts. Click column headers to sort.
              </CardDescription>
            </div>
            <div className="bg-slate-900/50 border border-slate-800 rounded px-3 py-2 text-xs text-slate-400 flex items-center gap-2">
              <Terminal className="h-3.5 w-3.5" />
              <span>
                CLI: <code className="text-slate-300">tidiness-manager issues {scenarioName} --limit 10</code>
              </span>
            </div>
          </div>
        </CardHeader>
        <CardContent className="p-0">
          <div className="overflow-x-auto -mx-4 sm:mx-0">
            <table className="w-full min-w-[600px]" data-testid="file-table" role="table" aria-label="Files in scenario with issues and metrics">
              <thead className="border-b border-white/10" role="rowgroup">
                <tr>
                  <th
                    className="text-left p-2 sm:p-4 cursor-pointer hover:bg-white/5 transition-colors font-medium text-xs sm:text-sm text-slate-400"
                    onClick={() => handleSort("path")}
                    onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); handleSort("path"); } }}
                    tabIndex={0}
                    role="button"
                    aria-label={`Sort by file path, currently ${sortField === "path" ? (sortDirection === "asc" ? "ascending" : "descending") : "not sorted"}`}
                    data-testid="file-table-header-path"
                  >
                    <div className="flex items-center gap-2">
                      File Path
                      <ArrowUpDown className="h-4 w-4" aria-hidden="true" />
                    </div>
                  </th>
                  <th
                    className="text-right p-2 sm:p-4 cursor-pointer hover:bg-white/5 transition-colors font-medium text-xs sm:text-sm text-slate-400"
                    onClick={() => handleSort("lines")}
                    onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); handleSort("lines"); } }}
                    tabIndex={0}
                    role="button"
                    aria-label={`Sort by line count, currently ${sortField === "lines" ? (sortDirection === "asc" ? "ascending" : "descending") : "not sorted"}`}
                    data-testid="file-table-header-lines"
                  >
                    <div className="flex items-center justify-end gap-2">
                      Lines
                      <ArrowUpDown className="h-4 w-4" aria-hidden="true" />
                    </div>
                  </th>
                  <th
                    className="text-right p-2 sm:p-4 cursor-pointer hover:bg-white/5 transition-colors font-medium text-xs sm:text-sm text-slate-400"
                    onClick={() => handleSort("totalIssues")}
                    onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); handleSort("totalIssues"); } }}
                    tabIndex={0}
                    role="button"
                    aria-label={`Sort by total issues, currently ${sortField === "totalIssues" ? (sortDirection === "asc" ? "ascending" : "descending") : "not sorted"}`}
                    data-testid="file-table-header-issues"
                  >
                    <div className="flex items-center justify-end gap-2">
                      <span className="hidden sm:inline">Total Issues</span>
                      <span className="sm:hidden">Issues</span>
                      <ArrowUpDown className="h-4 w-4" aria-hidden="true" />
                    </div>
                  </th>
                  <th
                    className="text-right p-2 sm:p-4 cursor-pointer hover:bg-white/5 transition-colors font-medium text-xs sm:text-sm text-slate-400"
                    onClick={() => handleSort("visit_count")}
                    onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); handleSort("visit_count"); } }}
                    tabIndex={0}
                    role="button"
                    aria-label={`Sort by visit count, currently ${sortField === "visit_count" ? (sortDirection === "asc" ? "ascending" : "descending") : "not sorted"}`}
                    data-testid="file-table-header-visit-count"
                    title="Number of times this file has been analyzed by smart scans. Used by visited-tracker to prioritize stale files."
                  >
                    <div className="flex items-center justify-end gap-2">
                      Visits
                      <ArrowUpDown className="h-4 w-4" aria-hidden="true" />
                    </div>
                  </th>
                  <th className="text-right p-2 sm:p-4 font-medium text-xs sm:text-sm text-slate-400">
                    Actions
                  </th>
                </tr>
              </thead>
              <tbody role="rowgroup">
                {sortedFiles.map((file) => (
                  <tr
                    key={file.path}
                    className="border-b border-white/5 hover:bg-white/5 transition-colors"
                    data-testid="file-table-row"
                  >
                    <td className="p-2 sm:p-4">
                      <div className="flex items-center gap-2 flex-wrap">
                        {file.is_long_file && (
                          <Badge variant="warning" size="sm">LONG</Badge>
                        )}
                        <span className="font-mono text-xs sm:text-sm text-slate-200 break-all">{file.path}</span>
                      </div>
                    </td>
                    <td className="p-2 sm:p-4 text-right">
                      <span className={cn(
                        "text-sm font-medium",
                        file.is_long_file ? "text-yellow-400" : "text-slate-300"
                      )}>
                        {file.lines}
                      </span>
                    </td>
                    <td className="p-2 sm:p-4 text-right">
                      <div className="flex flex-col items-end gap-1">
                        <span className={cn(
                          "text-sm font-medium",
                          file.totalIssues > 5 ? "text-red-400" : "text-slate-300"
                        )}>
                          {file.totalIssues}
                        </span>
                        {file.totalIssues > 0 && file.lint_issues != null && file.type_issues != null && file.ai_issues != null && (
                          <span className="text-xs text-slate-500">
                            {file.lint_issues}L · {file.type_issues}T · {file.ai_issues}AI
                          </span>
                        )}
                      </div>
                    </td>
                    <td className="p-2 sm:p-4 text-right">
                      <span className="text-sm text-slate-300">{file.visit_count}</span>
                    </td>
                    <td className="p-2 sm:p-4 text-right">
                      <Button
                        variant="ghost"
                        size="sm"
                        onClick={() => navigate(`/scenario/${scenarioName}/file/${encodeURIComponent(file.path)}`)}
                        className="text-xs sm:text-sm"
                      >
                        <span className="hidden sm:inline">View Details</span>
                        <span className="sm:hidden">View</span>
                      </Button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </CardContent>
      </Card>
    </div>
  );
}
