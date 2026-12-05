import { WarningCircle } from "@phosphor-icons/react"
import { Suspense, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react"
import { createPortal } from "react-dom"
import { Outlet, useLocation, useNavigationType } from "react-router"

import type { Session } from "@/api/types"
import { AppSidebar } from "@/components/app-sidebar"
import { CommandMenu } from "@/components/command-menu"
import { ExplainBubble } from "@/components/explain-bubble"
import { FeedbackDialog } from "@/components/feedback/feedback-dialog"
import { ErrorBoundary } from "@/components/error-boundary"
import { Toaster } from "@/components/optics/sonner"
import { SidebarInset, SidebarProvider, SidebarTrigger, useSidebar } from "@/components/optics/sidebar"
import { NotificationMenu } from "@/components/notification-menu"
import { ObserverBubble } from "@/components/observer-bubble"
import { PageSkeleton } from "@/components/page"
import { ProjectSwitcher } from "@/components/project-switcher"
import { themeIcons, themeLabels, themeOrder } from "@/components/shell/theme-options"
import { TopBarContext } from "@/components/shell/top-bar"
import { UsagePopover } from "@/components/usage-popover"
import { ViewSwitchControl } from "@/components/view-switch"
import { ProjectSync } from "@/lib/projects"
import { useApp } from "@/lib/store"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

type SignedIn = Extract<Session, { signedIn: true }>

export function TopBarActions({ children }: { children: ReactNode }) {
  const { slot } = useContext(TopBarContext)
  return slot ? createPortal(children, slot) : null
}

export function ThemeSwitch({ className }: { className?: string }) {
  const pref = useApp((s) => s.themePref)
  const setPref = useApp((s) => s.setThemePref)
  return (
    <div role="group" aria-label="Theme" className={cn("bg-muted/60 inline-flex rounded-lg border p-0.5", className)}>
      {themeOrder.map((key) => {
        const Glyph = themeIcons[key]
        return (
          <Tip key={key} label={themeLabels[key]}>
            <button
              type="button"
              aria-pressed={pref === key}
              aria-label={themeLabels[key]}
              onClick={() => setPref(key)}
              className={cn(
                "text-muted-foreground hover:text-foreground grid h-7 w-8 place-items-center rounded-md outline-none transition-colors",
                pref === key && "bg-background text-foreground shadow-sm ring-1 ring-black/5 dark:ring-white/10",
              )}
            >
              <Glyph className="size-4" aria-hidden />
            </button>
          </Tip>
        )
      })}
    </div>
  )
}

function MobileSidebarTrigger() {
  const { isMobile } = useSidebar()
  if (isMobile === false) return null
  return <SidebarTrigger aria-label="Open menu" className={isMobile === null ? "lg:hidden" : undefined} />
}

function useTopOnNewPage() {
  const { pathname, hash } = useLocation()
  const type = useNavigationType()
  const main = useRef<HTMLDivElement>(null)
  const last = useRef(pathname)
  useEffect(() => {
    if (last.current === pathname) return
    last.current = pathname
    if (type !== "POP" && !hash && main.current) main.current.scrollTop = 0
  }, [pathname, hash, type])
  return main
}

export function AppShell({ user }: { user: SignedIn }) {
  const [slot, setSlot] = useState<HTMLElement | null>(null)
  const [viewSwitchPages, setViewSwitchPages] = useState(0)
  const registerViewSwitch = useCallback(() => {
    setViewSwitchPages((n) => n + 1)
    return () => setViewSwitchPages((n) => n - 1)
  }, [])
  const topBar = useMemo(() => ({ slot, registerViewSwitch }), [slot, registerViewSwitch])
  const main = useTopOnNewPage()
  return (
    <SidebarProvider
      defaultOpen={!document.cookie.split("; ").includes("sidebar_state=false")}
      className="h-dvh min-h-0 overflow-hidden"
      style={{ "--sidebar-width": "18rem" } as React.CSSProperties}
    >
      <a href="#main" className="bg-primary text-primary-foreground sr-only z-50 rounded-lg px-3 py-2 text-sm focus:not-sr-only focus:fixed focus:top-2 focus:left-2">
        Skip to content
      </a>
      <AppSidebar user={user} />
      <SidebarInset className="flex h-dvh min-w-0 flex-1 flex-col overflow-hidden">
        {user.environment === "staging" && (
          <div
            role="status"
            className="flex flex-wrap items-center justify-between gap-2 border-b border-warning/40 bg-warning/15 px-3 py-1.5 text-xs text-foreground"
          >
            <div className="flex items-center gap-2 font-medium">
              <WarningCircle className="size-4 shrink-0" aria-hidden />
              <span className="rounded bg-warning/25 px-1.5 py-0.5 font-mono text-[0.6875rem] font-semibold uppercase tracking-wide">
                Staging sandbox
              </span>
              <span>
                Safe test environment · state branch <code className="font-mono">{user.stateBranch || "staging"}</code> — production projects are isolated
              </span>
            </div>
          </div>
        )}
        <header className="bg-background flex h-12 shrink-0 items-center gap-2 border-b px-3">
          <MobileSidebarTrigger />
          <ProjectSwitcher />
          <div ref={setSlot} className="flex min-w-0 flex-1 items-center justify-end gap-2" />
          {viewSwitchPages > 0 && <ViewSwitchControl />}
          <UsagePopover />
          <NotificationMenu />
        </header>
        <TopBarContext.Provider value={topBar}>
          <div ref={main} id="main" tabIndex={-1} className="@container/main min-h-0 flex-1 overflow-y-auto overscroll-contain pb-16 outline-none has-[[data-fill-page]]:pb-0">
            <ErrorBoundary>
              <Suspense fallback={<div className="p-6"><PageSkeleton /></div>}>
                <Outlet />
              </Suspense>
            </ErrorBoundary>
          </div>
        </TopBarContext.Provider>
      </SidebarInset>
      <CommandMenu user={user} />
      <FeedbackDialog />
      <ExplainBubble />
      <ObserverBubble operator={user.operator} />
      <ProjectSync />
      <Toaster besideBubble />
    </SidebarProvider>
  )
}
