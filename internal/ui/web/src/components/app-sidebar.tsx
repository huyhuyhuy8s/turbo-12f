import { MagnifyingGlass, SidebarSimple, Sparkle } from "@phosphor-icons/react"
import { useEffect, useState, type ReactNode } from "react"
import { Link, NavigationType, useLocation, useNavigationType } from "react-router"

import type { Session } from "@/api/types"
import { Brand } from "@/components/brand"
import { Sidebar, SidebarContent, SidebarFooter, SidebarHeader, SidebarMenu, SidebarMenuButton, SidebarMenuItem, SidebarRail, useSidebar } from "@/components/optics/sidebar"
import { NewConversationRow, rail, railIcon } from "@/components/shell/nav-rows"
import { ConversationPanel, ConversationSettingsPanel, EvidencePanel } from "@/components/shell/conversation-panel"
import { PanelStage } from "@/components/shell/panel-stage"
import { ConversationsPanel, ProjectRoot, ProjectSettingsPanel } from "@/components/shell/project-panel"
import { useProjectRole } from "@/components/shell/project-role"
import { useSidebarModel, type Scope } from "@/components/shell/sidebar-model"
import { TeamPanel, TeamRoot, inTeam } from "@/components/shell/team-panel"
import { TeamSwitcher } from "@/components/shell/team-switcher"
import { usePlace } from "@/components/shell/use-place"
import { UserMenu } from "@/components/shell/user-menu"
import { pollUnlessAway } from "@/lib/away"
import { fetchHome } from "@/lib/home"
import { parseNavPath } from "@/lib/nav-context"
import { useConversationActions } from "@/lib/conversation-actions"
import { refreshProjects } from "@/lib/projects"
import { useApp } from "@/lib/store"
import { useUnseenRelease } from "@/lib/changelog"
import { useTeamScope } from "@/lib/team-scope"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

type SignedIn = Extract<Session, { signedIn: true }>

function ChangelogFooterLink({
  user,
  pathname,
  collapsed,
  onNavigate,
}: {
  user: SignedIn
  pathname: string
  collapsed: boolean
  onNavigate: () => void
}) {
  const unseen = useUnseenRelease(user.email, user.releaseVersion)
  const verLabel = user.releaseVersion ? `v${user.releaseVersion}` : "Changelog"
  const active = pathname === "/changelog"
  const highlight = unseen && !active

  if (collapsed) {
    const label = highlight ? `New release ${verLabel} · Changelog` : user.releaseVersion ? `${verLabel} · Changelog` : "Changelog"
    return (
      <Tip label={label}>
        <Link
          to="/changelog"
          aria-label={label}
          aria-current={active ? "page" : undefined}
          onClick={onNavigate}
          className={cn(
            "text-muted-foreground hover:bg-sidebar-accent hover:text-foreground relative grid size-8 place-items-center rounded-lg transition-colors",
            active && "bg-sidebar-accent text-foreground",
            highlight && "bg-primary/10 text-primary",
          )}
        >
          <Sparkle className="size-4" aria-hidden />
          {highlight && <span aria-hidden className="bg-primary absolute top-1.5 right-1.5 size-1.5 rounded-full" />}
        </Link>
      </Tip>
    )
  }

  return (
    <Link
      to="/changelog"
      aria-current={active ? "page" : undefined}
      onClick={onNavigate}
      className={cn(
        "text-muted-foreground hover:bg-sidebar-accent hover:text-foreground flex min-h-7 items-center justify-between gap-2 rounded-lg px-2 py-1 text-xs transition-colors",
        active && "bg-sidebar-accent text-foreground",
        highlight && "bg-primary/10 text-foreground font-medium",
      )}
    >
      <span className="inline-flex items-center gap-1.5">
        <Sparkle className={cn("size-3.5 shrink-0", highlight && "text-primary")} aria-hidden />
        <span>{highlight ? "What's new" : "Changelog"}</span>
      </span>
      <span className="inline-flex items-center gap-1.5 font-mono tabular-nums">
        {highlight && <span aria-hidden className="bg-primary size-1.5 rounded-full" />}
        {user.releaseVersion && <span>{verLabel}</span>}
      </span>
    </Link>
  )
}

const EARLY_PROJECTS_MS = 1000
const DRAFT_REFRESH_MS = 20_000

function useHomeSync() {
  const hasHome = useApp((s) => s.home !== null)
  const place = usePlace()
  useEffect(() => {
    if (hasHome) return
    const ctl = new AbortController()
    void fetchHome(ctl.signal).catch(() => undefined)
    const early = setTimeout(() => void refreshProjects(), EARLY_PROJECTS_MS)
    return () => {
      clearTimeout(early)
      ctl.abort()
    }
  }, [hasHome])
  const inDraft = place.kind === "draft"
  useEffect(() => {
    if (!inDraft) return
    return pollUnlessAway(() => void fetchHome().catch(() => undefined), DRAFT_REFRESH_MS)
  }, [inDraft])
}

type Drill = "conversations" | "conversation" | "evidence" | "convsettings" | "projsettings" | "team" | null

const drillDepth: Record<Exclude<Drill, null> | "root", number> = { root: 0, team: 1, conversations: 1, projsettings: 1, conversation: 2, evidence: 3, convsettings: 3 }

const parent: Record<Exclude<Drill, null>, Drill> = { conversations: null, conversation: "conversations", evidence: "conversation", convsettings: "conversation", projsettings: null, team: null }

function drillFor(pathname: string): Drill {
  const here = parseNavPath(pathname)
  if (here.kind === "conversation") return here.drill === "evidence" ? "evidence" : here.drill === "settings" ? "convsettings" : "conversation"
  if (here.kind === "project" && /^\/p\/[^/]+\/settings(\/|$)/.test(pathname)) return "projsettings"
  return inTeam(pathname) ? "team" : null
}

function useDrill(pathname: string, key: string, type: NavigationType) {
  const [visit, setVisit] = useState({ key, pathname })
  if (visit.key !== key && (type !== NavigationType.Replace || visit.pathname !== pathname)) setVisit({ key, pathname })
  const [chosen, setChosen] = useState<{ visit: string; drill: Drill } | null>(null)
  const drill = chosen?.visit === visit.key && visit.pathname === pathname ? chosen.drill : drillFor(pathname)
  return [drill, (next: Drill) => setChosen({ visit: visit.key, drill: next })] as const
}

function Find({ collapsed }: { collapsed: boolean }) {
  const setCommandOpen = useApp((s) => s.setCommandOpen)
  if (collapsed) {
    return (
      <SidebarMenu className="items-center px-1.5">
        <SidebarMenuItem>
          <SidebarMenuButton tooltip="Find" aria-label="Find" aria-keyshortcuts="F" onClick={() => setCommandOpen(true)} className={rail}>
            <MagnifyingGlass className={railIcon} aria-hidden />
          </SidebarMenuButton>
        </SidebarMenuItem>
      </SidebarMenu>
    )
  }
  return (
    <div className="px-2">
      <button
        type="button"
        aria-keyshortcuts="F"
        onClick={() => setCommandOpen(true)}
        className="border-sidebar-border bg-sidebar-accent/40 text-muted-foreground hover:bg-sidebar-accent flex min-h-9 w-full items-center gap-2 rounded-lg border px-2.5 py-1.5 text-sm outline-none"
      >
        <MagnifyingGlass className="size-4 shrink-0" aria-hidden />
        <span className="flex-1 text-left">Find…</span>
        <kbd aria-hidden className="bg-muted rounded border px-1.5 font-mono text-[0.625rem]">F</kbd>
      </button>
    </div>
  )
}

export function AppSidebar({ user }: { user: SignedIn }) {
  const { state, setOpenMobile, isMobile, toggleSidebar } = useSidebar()
  useHomeSync()
  const { pathname, key } = useLocation()
  const navigation = useNavigationType()
  const place = usePlace()
  const scope = useTeamScope()
  const setActiveTeam = useApp((s) => s.setActiveTeam)
  const draftTeam = place.kind === "draft" ? place.team : undefined
  useEffect(() => {
    if (draftTeam) setActiveTeam(draftTeam)
  }, [draftTeam, setActiveTeam])
  const actions = useConversationActions()
  const [drill, setDrill] = useDrill(pathname, key, navigation)
  const model = useSidebarModel(place.kind === "project" ? place.name : "")
  const role = useProjectRole(place.kind === "project" ? place.name : "")
  const client = role === "client"
  const collapsed = state === "collapsed" && !isMobile
  const onNavigate = () => setOpenMobile(false)
  const open = (next: Drill) => {
    setDrill(next)
    if (collapsed) toggleSidebar()
  }

  const needs = model.drafts.reduce((n, d) => n + d.needs, 0) + model.projects.reduce((n, p) => n + p.needs, 0)
  const entry: Scope | undefined = place.kind === "project" ? model.projects.find((p) => p.name === place.name) : place.kind === "draft" ? model.drafts.find((d) => d.conv.id === place.conversation) : undefined
  const projectName = entry?.kind === "project" ? entry.name : ""
  const here = parseNavPath(pathname)
  const conv = here.kind === "conversation" ? entry?.convs.find((c) => c.id === here.id) : undefined
  const back = (from: Exclude<Drill, null>) => () => setDrill(parent[from])
  const openConversation = () => {
    setDrill("conversation")
    onNavigate()
  }

  const shown = ((): { level: Exclude<Drill, null> | "root"; panel: ReactNode } => {
    if (entry && conv && collapsed && (drill === "conversation" || drill === "evidence" || drill === "convsettings")) {
      return {
        level: "conversation",
        panel: <ConversationPanel conv={conv} project={projectName} pathname={pathname} collapsed actions={actions} onBack={back("conversation")} onOpen={(next) => open(next === "evidence" ? "evidence" : "convsettings")} onNavigate={onNavigate} />,
      }
    }
    if (entry && collapsed) return { level: "root", panel: <ProjectRoot entry={entry} pathname={pathname} onNavigate={onNavigate} collapsed client={client} actions={actions} onOpenConversations={() => open("conversations")} onOpenSettings={() => open("projsettings")} /> }
    if (entry && drill === "conversations") return { level: "conversations", panel: <ConversationsPanel entry={entry} pathname={pathname} onNavigate={openConversation} actions={actions} onBack={back("conversations")} /> }
    if (entry && conv && drill === "conversation") return { level: "conversation", panel: <ConversationPanel conv={conv} project={projectName} pathname={pathname} actions={actions} onBack={back("conversation")} onOpen={(next) => open(next === "evidence" ? "evidence" : "convsettings")} onNavigate={onNavigate} /> }
    if (entry && conv && drill === "evidence") return { level: "evidence", panel: <EvidencePanel conv={conv} pathname={pathname} onBack={back("evidence")} onNavigate={onNavigate} /> }
    if (entry && conv && drill === "convsettings") return { level: "convsettings", panel: <ConversationSettingsPanel conv={conv} project={projectName} actions={actions} pathname={pathname} onBack={back("convsettings")} onNavigate={onNavigate} /> }
    if (entry?.kind === "project" && !client && drill === "projsettings") return { level: "projsettings", panel: <ProjectSettingsPanel entry={entry} isAdmin={role === "admin"} pathname={pathname} onBack={back("projsettings")} onNavigate={onNavigate} /> }
    if (entry) return { level: "root", panel: <ProjectRoot entry={entry} pathname={pathname} onNavigate={onNavigate} collapsed={false} client={client} actions={actions} onOpenConversations={() => open("conversations")} onOpenSettings={() => open("projsettings")} /> }
    const rawPathTeam = /^\/t\/([^/]+)/.exec(pathname)?.[1]
    let pathTeam = ""
    if (rawPathTeam) {
      try {
        pathTeam = decodeURIComponent(rawPathTeam)
      } catch {
        pathTeam = rawPathTeam
      }
    }
    const teamSlug = pathTeam || scope.current?.slug || ""
    if (place.kind === "workspace" && drill === "team" && !collapsed && teamSlug) return { level: "team", panel: <TeamPanel team={teamSlug} onBack={() => setDrill(null)} onNavigate={onNavigate} /> }
    return { level: "root", panel: <TeamRoot user={user} drafts={model.drafts} projects={model.projects} needs={needs} hasTeam={Boolean(scope.current)} pathname={pathname} collapsed={collapsed} actions={actions} onNavigate={onNavigate} onOpenTeam={() => open("team")} /> }
  })()
  const { level, panel } = shown

  return (
    <Sidebar collapsible="icon" aria-label="Main">
      <SidebarHeader className="gap-0 p-0">
        <div className={cn("flex h-12 items-center border-b", collapsed ? "justify-center" : "justify-between pr-2 pl-4")}>
          <Brand compact={collapsed} />
          {!collapsed && !isMobile && (
            <Tip label="Collapse sidebar (Ctrl+B)">
              <button
                type="button"
                aria-label="Collapse sidebar"
                onClick={toggleSidebar}
                className="text-muted-foreground hover:bg-sidebar-accent hover:text-foreground grid size-8 place-items-center rounded-lg outline-none"
              >
                <SidebarSimple className="size-[18px]" aria-hidden />
              </button>
            </Tip>
          )}
        </div>
        <div className="flex flex-col gap-2 pt-2">
          {collapsed ? (
            <SidebarMenu className="items-center px-1.5">
              <SidebarMenuItem>
                <SidebarMenuButton tooltip="Expand sidebar" aria-label="Expand sidebar" onClick={toggleSidebar} className={rail}>
                  <SidebarSimple className={railIcon} aria-hidden />
                </SidebarMenuButton>
              </SidebarMenuItem>
            </SidebarMenu>
          ) : (
            <div className="px-2">
              <TeamSwitcher onNavigate={onNavigate} />
            </div>
          )}
          <Find collapsed={collapsed} />
          <SidebarMenu className="px-2 group-data-[collapsible=icon]:items-center group-data-[collapsible=icon]:px-1.5">
            <NewConversationRow to={projectName ? `/?project=${encodeURIComponent(projectName)}` : "/"} active={pathname === "/"} collapsed={collapsed} onNavigate={onNavigate} />
          </SidebarMenu>
        </div>
      </SidebarHeader>
      <SidebarContent className="gap-0 pb-4">
        <PanelStage
          group={String(collapsed)}
          id={`${entry ? (entry.kind === "draft" ? `draft:${entry.conv.id}` : entry.name) : place.kind}:${level}`}
          depth={(entry ? 1 : 0) + drillDepth[level]}
        >
          {panel}
        </PanelStage>
      </SidebarContent>
      <SidebarFooter className="border-sidebar-border gap-1.5 border-t p-2 group-data-[collapsible=icon]:items-center group-data-[collapsible=icon]:px-1.5">
        <UserMenu user={user} collapsed={collapsed} />
        <ChangelogFooterLink user={user} pathname={pathname} collapsed={collapsed} onNavigate={onNavigate} />
      </SidebarFooter>
      <SidebarRail />
    </Sidebar>
  )
}
