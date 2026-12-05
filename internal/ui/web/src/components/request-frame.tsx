import { ArrowSquareOut, FolderSimple, GithubLogo } from "@phosphor-icons/react"
import { useEffect, type ReactNode } from "react"
import { Link } from "react-router"

import { Badge } from "@/components/optics/badge"
import { Skeleton } from "@/components/optics/skeleton"
import { StatusDot } from "@/components/status"
import { TitleTip } from "@/components/title-tip"
import { CopyButton } from "@/components/ui-kit"
import { useTopBarViewSwitch } from "@/components/view-switch"
import { resolveSources, safeGitHubIssueURL } from "@/lib/github-issue"
import { safeGitHubRepoURL } from "@/lib/github-repo"
import { projectPath } from "@/lib/request-tabs"
import { useApp, type RequestHead } from "@/lib/store"
import type { Page } from "@/lib/use-page"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

const quietLink =
  "hover:text-foreground inline-flex min-w-0 max-w-full items-center gap-1 rounded font-mono text-xs underline underline-offset-4 outline-none"

export function RequestFrame({
  id,
  page,
  tester = false,
  fill = false,
  children,
}: {
  id: string
  page: Page<RequestHead>
  tester?: boolean
  fill?: boolean
  children: ReactNode
}) {
  useTopBarViewSwitch(!tester)
  const cached = useApp((s) => s.heads[id])
  const known = useApp((s) => s.home?.requests.find((r) => r.id === id))
  const setHead = useApp((s) => s.setHead)

  const base = page.data
  const fresh = base?.title ? base : null
  useEffect(() => {
    if (fresh) {
      setHead(id, {
        title: fresh.title,
        fullTitle: fresh.fullTitle,
        now: fresh.now,
        state: fresh.state,
        waitPaused: fresh.waitPaused,
        project: fresh.project,
        repository: fresh.repository,
        source: fresh.source,
        sources: fresh.sources,
        maxIssues: fresh.maxIssues,
      })
    }
  }, [id, fresh, setHead])

  const head = fresh ?? cached ?? known
  const title = head?.title || (tester ? "Bug bash" : page.loading ? "" : id)
  const fullTitle = head?.fullTitle || title
  const now = head?.now || ""
  const paused = head?.waitPaused === true
  const state = paused ? "Paused" : head?.state || ""
  const project = head?.project || ""
  const repository = head?.repository
  const repoHref = safeGitHubRepoURL(repository)
  const sources = resolveSources(head?.sources, head?.source)

  return (
    <div data-fill-page={fill ? "" : undefined} className={cn("flex flex-col", fill ? "h-full min-h-[24rem]" : "min-h-full")}>
      <header className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1.5 border-b-2 border-dashed border-plum-rule px-4 py-3 @3xl/main:px-6 @5xl/main:px-8">
        {title ? (
          <h1 className="min-w-0 max-w-full truncate text-xl leading-tight font-semibold @3xl/main:text-2xl">
            <TitleTip shown={title} full={fullTitle}>
              {title}
            </TitleTip>
          </h1>
        ) : (
          <Skeleton className="h-7 w-64 max-w-full" aria-label="Loading the title" />
        )}
        {state && (
          <Tip label={now || undefined}>
            <Badge variant="outline" className="min-h-6 shrink-0 gap-1.5 px-2.5 text-xs capitalize">
              <StatusDot now={now} tone={paused ? "neutral" : undefined} />
              {state}
            </Badge>
          </Tip>
        )}
        <span className="text-muted-foreground inline-flex shrink-0 items-center font-mono text-xs">
          {id}
          <CopyButton text={id} label="Copy conversation id" />
        </span>
        {project && (
          <Link to={projectPath(project)} className={cn(quietLink, "text-muted-foreground")}>
            <FolderSimple className="size-3.5 shrink-0" aria-hidden />
            <span className="truncate">{project}</span>
          </Link>
        )}
        {repoHref && (
          <a href={repoHref} target="_blank" rel="noopener noreferrer" className={cn(quietLink, "text-muted-foreground")}>
            <GithubLogo className="size-3.5 shrink-0" aria-hidden />
            <span className="truncate">{repository?.slug || repoHref}</span>
            <ArrowSquareOut className="size-3 shrink-0" aria-hidden />
          </a>
        )}
        {sources.map((src) => {
          const href = safeGitHubIssueURL(src)
          if (!href) return null
          return (
            <Tip key={src.ref} label={src.title || href}>
              <a href={href} target="_blank" rel="noopener noreferrer" className={cn(quietLink, "text-muted-foreground")}>
                <GithubLogo className="size-3.5 shrink-0" aria-hidden />
                <span className="truncate">{src.ref || href}</span>
                {src.state === "closed" && <span>(closed)</span>}
                <ArrowSquareOut className="size-3 shrink-0" aria-hidden />
              </a>
            </Tip>
          )
        })}
      </header>
      <div className={cn("flex-1 px-4 @3xl/main:px-6 @5xl/main:px-8", fill ? "flex min-h-0 flex-col pt-3" : "py-5")}>{children}</div>
    </div>
  )
}
