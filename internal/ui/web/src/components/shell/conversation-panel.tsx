import { Trash } from "@phosphor-icons/react"
import { useState } from "react"

import { SidebarMenu } from "@/components/optics/sidebar"
import { DeleteDialog } from "@/components/shell/conversation-dialogs"
import { ConversationMenu } from "@/components/shell/conversation-node"
import { BackHeader, DrillRow, NavLink, Panel, focusRing } from "@/components/shell/nav-rows"
import type { SidebarConv } from "@/components/shell/sidebar-model"
import type { ConversationActions } from "@/lib/conversation-actions"
import { chatLink, conversationPath, evidenceLink, evidenceLinks, overviewLink, settingsLink, settingsLinks, signoffLink, type ConversationLink } from "@/lib/request-tabs"
import { plainTitle } from "@/lib/text"
import { cn } from "@/lib/utils"

type Common = { conv: SidebarConv; pathname: string; onNavigate: () => void }

function onPage(pathname: string, id: string, link: ConversationLink): boolean {
  const to = conversationPath(id, link.path)
  return link.path === "" ? pathname === to : pathname === to || pathname.startsWith(`${to}/`)
}

function PagesPanel({ title, links, conv, pathname, onBack, onNavigate }: Common & { title: string; links: ConversationLink[]; onBack: () => void }) {
  return (
    <Panel label={title}>
      <BackHeader title={title} name={title} onBack={onBack} />
      <SidebarMenu className="gap-0.5">
        {links.map((l) => (
          <NavLink key={l.path} collapsed={false} to={conversationPath(conv.id, l.path)} label={l.label} icon={l.icon} active={onPage(pathname, conv.id, l)} onNavigate={onNavigate} />
        ))}
      </SidebarMenu>
    </Panel>
  )
}

export function EvidencePanel(props: Common & { onBack: () => void }) {
  return <PagesPanel {...props} title="Evidence" links={evidenceLinks} />
}

export function ConversationSettingsPanel({
  conv,
  project,
  actions,
  pathname,
  onBack,
  onNavigate,
}: Common & { project: string; actions: ConversationActions; onBack: () => void }) {
  const [confirmDelete, setConfirmDelete] = useState(false)
  return (
    <>
      <Panel label="Settings">
        <BackHeader title="Settings" name="Settings" onBack={onBack} />
        <SidebarMenu className="gap-0.5">
          {settingsLinks.map((l) => (
            <NavLink key={l.path} collapsed={false} to={conversationPath(conv.id, l.path)} label={l.label} icon={l.icon} active={onPage(pathname, conv.id, l)} onNavigate={onNavigate} />
          ))}
          {conv.canDelete && (
            <li className="mt-2 border-t pt-2">
              <button
                type="button"
                onClick={() => setConfirmDelete(true)}
                className={cn(
                  "text-destructive hover:bg-destructive/10 flex min-h-8 w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-left text-sm font-medium transition-colors",
                  focusRing,
                )}
              >
                <Trash className="size-4 shrink-0" aria-hidden />
                <span>Delete conversation</span>
              </button>
            </li>
          )}
        </SidebarMenu>
      </Panel>
      {confirmDelete && <DeleteDialog id={conv.id} title={conv.title} project={project} onClose={() => setConfirmDelete(false)} actions={actions} />}
    </>
  )
}

export function ConversationPanel({
  conv,
  project,
  pathname,
  collapsed = false,
  actions,
  onBack,
  onOpen,
  onNavigate,
}: Common & { project: string; collapsed?: boolean; actions: ConversationActions; onBack: () => void; onOpen: (panel: "evidence" | "settings") => void }) {
  const label = plainTitle(conv.title)
  const at = (l: ConversationLink) => conversationPath(conv.id, l.path)
  const row = { collapsed, onNavigate }
  const within = (prefix: string) => pathname === `/c/${conv.id}/${prefix}` || pathname.startsWith(`/c/${conv.id}/${prefix}/`)
  const menu = (
    <SidebarMenu aria-label="Conversation pages" className={cn("gap-0.5", collapsed && "px-2 pt-2 group-data-[collapsible=icon]:px-1.5")}>
      <NavLink {...row} to={at(overviewLink)} label={overviewLink.label} icon={overviewLink.icon} active={onPage(pathname, conv.id, overviewLink)} />
      <NavLink {...row} to={at(chatLink)} label={chatLink.label} icon={chatLink.icon} active={onPage(pathname, conv.id, chatLink)} />
      <DrillRow collapsed={collapsed} label={evidenceLink.label} icon={evidenceLink.icon} active={within("evidence")} onOpen={() => onOpen("evidence")} />
      <NavLink {...row} to={at(signoffLink)} label={signoffLink.label} icon={signoffLink.icon} active={onPage(pathname, conv.id, signoffLink)} needs={conv.needs ? 1 : 0} />
      <DrillRow collapsed={collapsed} label={settingsLink.label} icon={settingsLink.icon} active={within("settings")} onOpen={() => onOpen("settings")} />
    </SidebarMenu>
  )
  if (collapsed) return menu
  return (
    <Panel label="Conversation">
      <BackHeader title={<span className="truncate">{label}</span>} name={label} onBack={onBack} actions={<ConversationMenu conv={conv} project={project} actions={actions} />} />
      {menu}
    </Panel>
  )
}
