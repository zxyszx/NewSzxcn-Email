export type UpdateJob = { targetVersion: string; startedAt: number; previousStartedAt: string }
export type UpdateStatus = { currentVersion: string; stage: string; startedAt?: string; message: string }
export const updateWaitLimit = 16 * 60_000

export async function readUpdateStatus(signal?: AbortSignal): Promise<UpdateStatus> {
  const response = await fetch(`/api/admin/system/update/status?t=${Date.now()}`, {
    credentials: "include", cache: "no-store", signal,
  })
  if (response.status === 401 || response.status === 403) throw new Error("登录状态已失效，请重新登录后检查更新结果")
  if (!response.ok) throw new Error("服务暂时断开，正在等待恢复")
  return response.json()
}

export function readUpdateJob(key: string): UpdateJob | null {
  try {
    const job = JSON.parse(sessionStorage.getItem(key) || "null") as UpdateJob | null
    if (job && typeof job.targetVersion === "string" && typeof job.previousStartedAt === "string" && Number.isFinite(job.startedAt) && job.startedAt <= Date.now() && Date.now() - job.startedAt < 24 * 60 * 60_000) return job
  } catch { /* Storage may be unavailable in private browsing. */ }
  return null
}

export function saveUpdateJob(key: string, job: UpdateJob | null) {
  try {
    if (job) sessionStorage.setItem(key, JSON.stringify(job))
    else sessionStorage.removeItem(key)
  } catch { /* The current page can still monitor updates without storage. */ }
}

export function isTargetVersion(current: string, target: string) {
  return current.replace(/^v/, "") === target.replace(/^v/, "")
}
