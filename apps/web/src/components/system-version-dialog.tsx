import * as React from "react"
import { createPortal } from "react-dom"
import { useMutation, useQuery } from "@tanstack/react-query"
import { ArrowRight, Check, CheckCircle2, Clock3, Download, Loader2, RefreshCcw, ShieldCheck, TriangleAlert } from "lucide-react"
import { api } from "@/lib/api"
import { cn, formatDate } from "@/lib/utils"
import { useMe } from "@/hooks/use-me"
import { isTargetVersion, readUpdateJob, readUpdateStatus, saveUpdateJob, updateWaitLimit, type UpdateJob } from "@/lib/system-update"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog"

const frontendVersion = import.meta.env.VITE_APP_VERSION || "dev"

export function SystemVersionDialog({ mode = "sidebar", className, triggerContainer }: { mode?: "sidebar" | "inline"; className?: string; triggerContainer?: HTMLElement | null }) {
  const me = useMe()
  const [open, setOpen] = React.useState(false)
  const [job, setJob] = React.useState<UpdateJob | null>(null)
  const [stage, setStage] = React.useState("idle")
  const [message, setMessage] = React.useState("")
  const [failure, setFailure] = React.useState("")
  const [runningVersion, setRunningVersion] = React.useState("")
  const [monitorUntil, setMonitorUntil] = React.useState(0)
  const [elapsed, setElapsed] = React.useState(0)
  const [countdown, setCountdown] = React.useState<number | null>(null)
  const storageKey = `newszxcn:update:${me.data?.user.id || ""}`
  const restored = React.useRef(false)
  const version = useQuery({
    queryKey: ["admin", "system-version"],
    queryFn: api.systemVersion,
    staleTime: 5 * 60_000,
    retry: 1,
  })
  const currentVersion = runningVersion || version.data?.currentVersion || frontendVersion
  const isSystemAdmin = me.data?.user.role === "admin"
  const update = useMutation({
    mutationFn: async () => {
      const targetVersion = version.data?.latestVersion
      if (!targetVersion) throw new Error("请先重新检查最新版本")
      setFailure("")
      setStage("preparing")
      setMessage("正在备份数据库并提交更新请求")
      let previousStartedAt = ""
      try { previousStartedAt = (await readUpdateStatus(AbortSignal.timeout(5000))).startedAt || "" } catch {}
      const next = { targetVersion, startedAt: Date.now(), previousStartedAt }
      saveUpdateJob(storageKey, next)
      try {
        const result = await api.updateSystem()
        next.targetVersion = result.targetVersion
      } catch (error) {
        // A container restart can interrupt an already accepted request.
        if (!isUpdateConnectionInterruption(error)) {
          saveUpdateJob(storageKey, null)
          throw error
        }
      }
      saveUpdateJob(storageKey, next)
      setJob(next)
    },
    onError: (error) => {
      setStage("failed")
      setFailure(error.message)
    },
  })
  const busy = update.isPending || (!!job && !failure && countdown === null)

  React.useEffect(() => {
    if (!isSystemAdmin || restored.current) return
    restored.current = true
    const saved = readUpdateJob(storageKey)
    if (saved) { setJob(saved); setOpen(true) }
  }, [isSystemAdmin, storageKey])

  React.useEffect(() => {
    if (!job) return
    let cancelled = false
    let timer: number | undefined
    let controller: AbortController | undefined
    async function poll() {
      if (cancelled) return
      setElapsed(Math.floor((Date.now() - job!.startedAt) / 1000))
      if (Date.now() > Math.max(job!.startedAt + updateWaitLimit, monitorUntil)) {
        setFailure("等待超过 16 分钟，尚未确认更新结果。服务器可能仍在处理，请检查状态，勿重复发起更新。")
        setStage("timeout")
        return
      }
      controller = new AbortController()
      const timeout = window.setTimeout(() => controller?.abort(), 8000)
      try {
        const status = await readUpdateStatus(controller.signal)
        if (cancelled) return
        setRunningVersion(status.currentVersion)
        const belongsToJob = !!status.startedAt && status.startedAt !== job!.previousStartedAt
        if (belongsToJob && status.stage === "failed") {
          setStage("failed")
          setFailure(status.message || "更新失败，请检查服务器更新日志")
          saveUpdateJob(storageKey, null)
          return
        }
        if (isTargetVersion(status.currentVersion, job!.targetVersion) && (!belongsToJob || status.stage === "completed" || status.stage === "idle" || status.stage === "unknown")) {
          const health = await fetch(`/healthz?t=${Date.now()}`, { cache: "no-store", signal: controller.signal })
          if (health.ok && !cancelled) {
            setStage("completed")
            setMessage("目标版本已启动，服务检查通过")
            saveUpdateJob(storageKey, null)
            setCountdown(3)
            return
          }
        }
        setStage(belongsToJob ? status.stage : "waiting")
        setMessage(belongsToJob ? status.message : "更新请求已提交，正在等待更新服务接手")
      } catch (error) {
        if (cancelled) return
        if (error instanceof Error && error.message.includes("登录状态")) {
          setFailure(error.message)
          setStage("timeout")
          return
        }
        setStage("reconnecting")
        setMessage("服务连接暂时中断，正在自动重连；无需重复点击更新")
      } finally { window.clearTimeout(timeout) }
      if (!cancelled) timer = window.setTimeout(poll, 3000)
    }
    void poll()
    return () => { cancelled = true; clearTimeout(timer); controller?.abort() }
  }, [job, storageKey, monitorUntil])

  React.useEffect(() => {
    if (countdown === null) return
    if (countdown === 0) { window.location.reload(); return }
    const timer = window.setTimeout(() => setCountdown(countdown - 1), 1000)
    return () => window.clearTimeout(timer)
  }, [countdown])

  const trigger = mode === "inline" ? (
    <Button type="button" variant="outline" className={cn("h-11 justify-start gap-2 px-4 text-base font-normal", className)}>
      <RefreshCcw className="h-5 w-5 text-primary" />
      {currentVersion}
      {version.data?.updateAvailable && <Badge className="ml-1">可更新</Badge>}
    </Button>
  ) : (
    <Button
      type="button"
      variant={version.data?.updateAvailable ? "secondary" : "ghost"}
      className={cn("h-8 w-fit max-w-full justify-start gap-2 rounded-md px-2 text-xs font-medium group-data-[collapsible=icon]:hidden", className)}
      aria-label={`系统版本 ${currentVersion}`}
    >
      <span className="truncate">{currentVersion}</span>
      <span className={cn("h-2 w-2 shrink-0 rounded-full", version.data?.updateAvailable ? "bg-amber-500" : "bg-emerald-500")} aria-hidden="true" />
    </Button>
  )

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      {triggerContainer === undefined ? <DialogTrigger asChild>{trigger}</DialogTrigger> : triggerContainer ? createPortal(<DialogTrigger asChild>{trigger}</DialogTrigger>, triggerContainer) : null}
      <DialogContent className="max-h-[88svh] w-[calc(100%_-_2rem)] overflow-y-auto rounded-xl sm:max-w-xl">
        <DialogHeader>
          <div className="flex items-center justify-between gap-3 pr-7">
            <DialogTitle>系统更新</DialogTitle>
            <Button type="button" variant="ghost" size="icon" className="h-8 w-8" onClick={() => version.refetch()} disabled={version.isFetching || busy} aria-label="重新检查更新" title="重新检查更新">
              <RefreshCcw className={cn("h-4 w-4", version.isFetching && "animate-spin")} />
            </Button>
          </div>
        </DialogHeader>

        <div className="space-y-3">
          <div className="grid grid-cols-[1fr_auto_1fr] items-center gap-3 rounded-xl border bg-muted/30 p-5">
            <div className="min-w-0"><div className="text-xs text-muted-foreground">当前运行版本</div><div className="mt-2 break-all text-2xl font-semibold tabular-nums">{currentVersion}</div><div className="mt-2 text-xs text-muted-foreground">NewSzxcn 邮箱</div></div>
            <ArrowRight className="h-5 w-5 text-muted-foreground" aria-hidden="true" />
            <div className="min-w-0"><div className="text-xs text-muted-foreground">{job ? "本次目标版本" : "最新版本"}</div><div className="mt-2 break-all text-2xl font-semibold tabular-nums text-primary">{job?.targetVersion || version.data?.latestVersion || "待检查"}</div><div className="mt-2 text-xs text-muted-foreground">{version.data?.publishedAt ? formatDate(version.data.publishedAt) : "稳定发布"}</div></div>
          </div>

          {version.isLoading && <VersionState icon={<Loader2 className="animate-spin" />} title="正在检查更新" description="正在检查最新版本。" />}
          {version.isError && <VersionState icon={<TriangleAlert />} title="检查更新失败" description="无法获取版本信息，请稍后重新检查。" tone="warning" />}
          {version.data?.checkError && <VersionState icon={<TriangleAlert />} title="暂时无法检查更新" description={version.data.checkError} tone="warning" />}
          {!job && !update.isPending && version.data && !version.data.checkError && !version.data.updateAvailable && <VersionState icon={<CheckCircle2 />} title="已是最新版本" description="当前无需更新。" tone="success" />}
          {!job && !update.isPending && version.data?.updateAvailable && (
            <VersionState
              icon={<Download />}
              title="发现新版本"
              description={`${version.data.latestVersion} 已发布${version.data.publishedAt ? ` · ${formatDate(version.data.publishedAt)}` : ""}`}
              tone="warning"
            />
          )}

          {(job || update.isPending || failure) && (
            <div className="space-y-4 rounded-xl border p-4">
              <div className="flex items-center justify-between gap-3">
                <span className="flex items-center gap-2 font-medium">
                  {failure ? <TriangleAlert className="h-4 w-4 text-destructive" /> : countdown !== null ? <CheckCircle2 className="h-4 w-4 text-emerald-500" /> : <Loader2 className="h-4 w-4 animate-spin motion-reduce:animate-none text-primary" />}
                  {failure ? (stage === "timeout" ? "需要检查更新状态" : "更新未完成") : countdown !== null ? "更新成功" : "正在更新"}
                </span>
                {job && <span className="flex items-center gap-1 text-xs tabular-nums text-muted-foreground"><Clock3 className="h-3 w-3" />{Math.floor(elapsed / 60)} 分 {elapsed % 60} 秒</span>}
              </div>
              <ol className="grid grid-cols-2 gap-3 sm:grid-cols-4" aria-label="更新阶段">
                {["准备更新", "下载版本", "重启服务", "检查结果"].map((label, index) => {
                  const active = stageIndex(stage)
                  const done = countdown !== null || index < active
                  return <li key={label} className={cn("flex items-center gap-2 text-xs", index === active && !failure ? "font-medium text-primary" : "text-muted-foreground")}><span className={cn("flex h-6 w-6 shrink-0 items-center justify-center rounded-full border", done && "border-primary bg-primary text-primary-foreground", index === active && "border-primary")}>{done ? <Check className="h-3 w-3" /> : index + 1}</span>{label}</li>
                })}
              </ol>
              <p role={failure ? "alert" : "status"} className={cn("text-sm leading-relaxed", failure ? "text-destructive" : "text-muted-foreground")}>{failure || (countdown !== null ? `${message}，${countdown} 秒后自动刷新页面。` : message)}</p>
              {!failure && countdown === null && <p className="text-xs leading-relaxed text-muted-foreground">完成后自动刷新。关闭此窗口不影响更新，刷新页面后会继续检查进度。</p>}
              {stage === "timeout" && <Button variant="outline" size="sm" onClick={() => { setFailure(""); setMonitorUntil(Date.now() + updateWaitLimit); setJob(job ? { ...job } : null) }}>继续检查状态</Button>}
              {countdown !== null && <Button size="sm" onClick={() => window.location.reload()}>立即刷新</Button>}
            </div>
          )}

          {version.data?.updateAvailable && !version.data.updateEnabled && (
            <div className="rounded-md border p-3 text-sm text-muted-foreground">
              当前部署需要在服务器后台执行更新。
            </div>
          )}
        </div>

        {!job && !failure && !update.isPending && <div className="flex gap-2 text-xs leading-relaxed text-muted-foreground"><ShieldCheck className="mt-0.5 h-4 w-4 shrink-0" /><span>更新前自动备份数据库。更新期间网页可能短暂断开，服务恢复后自动检查新版本。</span></div>}
        <DialogFooter className="gap-2 border-t pt-4">
          <Button type="button" variant="outline" onClick={() => setOpen(false)}>{busy ? "后台继续更新" : "关闭"}</Button>
          {version.data?.updateAvailable && !job && <Button type="button" disabled={!isSystemAdmin || !version.data.updateEnabled || busy} onClick={() => update.mutate()}>
            {busy ? <Loader2 className="h-4 w-4 animate-spin motion-reduce:animate-none" /> : <Download className="h-4 w-4" />}
            {isSystemAdmin ? (busy ? "正在准备" : "备份并更新") : "仅超级管理员可更新"}
          </Button>}
          {stage === "failed" && job && <Button variant="outline" onClick={() => { setJob(null); setFailure(""); setStage("idle"); void version.refetch() }}>重新检查版本</Button>}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function VersionState({ icon, title, description, tone = "neutral" }: { icon: React.ReactNode; title: string; description: string; tone?: "neutral" | "success" | "warning" }) {
  return (
    <div className={cn(
      "flex items-start gap-3 rounded-md border p-4",
      tone === "success" && "border-emerald-200 bg-emerald-50 text-emerald-900 dark:border-emerald-900 dark:bg-emerald-950/30 dark:text-emerald-100",
      tone === "warning" && "border-amber-200 bg-amber-50 text-amber-900 dark:border-amber-900 dark:bg-amber-950/30 dark:text-amber-100",
    )}>
      <span className="mt-0.5 [&>svg]:h-5 [&>svg]:w-5">{icon}</span>
      <span className="min-w-0">
        <span className="block font-medium">{title}</span>
        <span className="mt-1 block text-sm opacity-75">{description}</span>
      </span>
    </div>
  )
}

function stageIndex(stage: string) {
  if (stage === "pulling") return 1
  if (["restarting", "reconnecting", "rolling_back"].includes(stage)) return 2
  if (["checking", "completed"].includes(stage)) return 3
  return 0
}

function isUpdateConnectionInterruption(error: unknown) {
  if (!(error instanceof Error)) return false
  return /(?:502|503|504|网络请求失败|无法连接后端服务|请求超时|failed to fetch|networkerror)/i.test(error.message)
}
