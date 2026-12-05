import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import { Link, MemoryRouter, Route, Routes, useLocation, useParams } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import { AppShell } from "@/components/app-shell"
import { setDetailedPreference, useDetailed, useTopBarViewSwitch } from "@/components/view-switch"
import type { Home, TeamRole } from "@/api/types"
import { useApp } from "@/lib/store"
import { emptyHome, observerOff, operatorUser, setupShellTestEnv, teardownShellTestEnv, viewerUser, type SignedIn } from "@/lib/test-utils"

const originalInnerWidth = window.innerWidth
const originalMatchMedia = window.matchMedia

function ProjectRouteProbe() {
  const { project } = useParams()
  return <div data-testid="project-route">{project}</div>
}

function Honours() {
  useTopBarViewSwitch()
  return <div data-testid="honours-route">{String(useDetailed())}</div>
}

function ConversationRouteProbe() {
  const { id } = useParams()
  return (
    <>
      <div data-testid="conv-route">{id}</div>
      <Link to={`/c/${id}/evidence/decisions`}>Open decisions from the page</Link>
      <Link to="?filter=open" replace>
        Filter this page
      </Link>
    </>
  )
}

function TeamRouteProbe() {
  const { pathname, search } = useLocation()
  return <div data-testid="team-route">{pathname}{search}</div>
}

const row = { project: "", now: "Discussing", state: "draft", tasksDone: 0, tasksTotal: 0, updated: 1 }

const richHome: Home = {
  ...emptyHome,
  projects: ["bakery-blog", "shop"],
  seen: ["bakery-blog", "shop"],
  requests: [
    { ...row, id: "c-1", title: "Add sourdough menu", fullTitle: "Add sourdough menu", project: "bakery-blog", now: "Building", state: "building", updated: 200 },
    { ...row, id: "c-2", title: "Fix checkout tax", fullTitle: "Fix checkout tax", project: "shop", now: "Being built", state: "building", updated: 100, running: true },
    { ...row, id: "c-3", title: "Gift cards", fullTitle: "Gift cards", project: "shop", now: "Done", state: "done:released", updated: 50, pinned: true },
  ],
  archivedRequests: [{ ...row, id: "c-4", title: "Old banner", fullTitle: "Old banner", project: "shop", updated: 10 }],
}

function stubApi(home: Home, seen: string[]) {
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/home") return home as never
    if (path === "/api/projects") return { seen } as never
    if (path === "/api/observer") return observerOff as never
    if (path === "/api/mode") return { mode: "default", by: "", at: "", canChange: true, error: "", modes: [] } as never
    if (path === "/api/approvals") return { pending: [], recent: [] } as never
    if (path.startsWith("/api/github/repos")) return { authenticated: false, repos: [] } as never
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })
}

function mountShell(initialRoute: string, user: SignedIn = operatorUser, seen: string[] = ["bakery-blog", "shop"], home: Home = { ...emptyHome, projects: seen, seen }) {
  useApp.setState({ session: user, home, homeAt: Date.now(), seen, seenSeq: 1 })
  stubApi(home, seen)
  return render(
    <MemoryRouter initialEntries={[initialRoute]}>
      <Routes>
        <Route element={<AppShell user={user} />}>
          <Route path="/" element={<div data-testid="home-route">Home</div>} />
          <Route path="/projects" element={<div data-testid="projects-route">All projects</div>} />
          <Route path="/honours" element={<Honours />} />
          <Route path="/t/:team/*" element={<TeamRouteProbe />} />
          <Route path="/observer" element={<div data-testid="observer-route">Observer</div>} />
          <Route path="/settings" element={<div data-testid="settings-route">Settings</div>} />
          <Route path="/p/:project/*" element={<ProjectRouteProbe />} />
          <Route path="/c/:id/*" element={<ConversationRouteProbe />} />
        </Route>
      </Routes>
    </MemoryRouter>,
  )
}

const mainNav = (container: HTMLElement) => container.querySelector('[aria-label="Main"]') as HTMLElement

beforeEach(() => {
  document.cookie = "sidebar_state=true; path=/"
  setupShellTestEnv("2026-11-26T10:00:00Z")
  vi.useRealTimers()
})

afterEach(() => {
  setDetailedPreference(false)
  document.cookie = "sidebar_state=true; path=/"
  Object.defineProperty(window, "innerWidth", { configurable: true, writable: true, value: originalInnerWidth })
  window.matchMedia = originalMatchMedia
  teardownShellTestEnv()
})

const alpha = { slug: "alpha", name: "Alpha", role: "admin" as const, caps: { run: true, answer: true, notes: true, signOff: true, manage: true }, canManage: true, memberCount: 1, projectCount: 1, projects: ["shop"] }

test("team scope: a flat list of sections, a Team drill-in, Settings link, Find, the account at the bottom, and every project of the team", () => {
  const draftAndTeams: Home = { ...richHome, teams: [alpha], projectTeams: { shop: "alpha", "bakery-blog": "alpha" }, requests: [...richHome.requests, { ...row, id: "c-9", title: "Bakery orders planner", fullTitle: "Bakery orders planner", project: "", draftProject: "bakery-orders", draftTeam: "alpha", now: "Asking", state: "draft", updated: 300 }] }
  const view = mountShell("/", operatorUser, ["bakery-blog", "shop"], draftAndTeams)
  const nav = mainNav(view.container)

  expect(within(nav).getByRole("link", { name: "New conversation" }).getAttribute("href")).toBe("/")
  expect(within(nav).getByRole("link", { name: "All projects" }).getAttribute("href")).toBe("/projects")
  expect(within(nav).getByRole("button", { name: "Team" })).toBeTruthy()
  expect(within(nav).getByRole("link", { name: "Usage" }).getAttribute("href")).toBe("/usage")
  expect(within(nav).getByRole("link", { name: "Observer" }).getAttribute("href")).toBe("/observer")
  expect(within(nav).getByRole("link", { name: "Connections" }).getAttribute("href")).toBe("/connections")
  expect(within(nav).getByRole("link", { name: "Settings" }).getAttribute("href")).toBe("/settings")
  expect(within(nav).getByRole("button", { name: /Find/ }).getAttribute("aria-keyshortcuts")).toBe("F")
  expect(within(nav).getByRole("button", { name: "Account menu" })).toBeTruthy()
  const labels = within(nav).getAllByRole("link").map((a) => a.textContent)
  expect(labels.indexOf("All projects")).toBe(labels.indexOf("New conversation") + 1)

  expect(within(nav).getByRole("link", { name: "shop" }).getAttribute("href")).toBe("/p/shop")
  expect(within(nav).getByRole("link", { name: "bakery-blog" }).getAttribute("href")).toBe("/p/bakery-blog")
  const draft = within(nav).getByRole("link", { name: /bakery-orders/ })
  expect(draft.getAttribute("href")).toBe("/c/c-9")
  expect(within(draft).getByText("Draft")).toBeTruthy()
  expect(within(nav).queryByRole("link", { name: "Fix checkout tax" })).toBeNull()
  const hrefs = within(nav).getAllByRole("link").map((a) => a.getAttribute("href"))
  expect(hrefs.indexOf("/c/c-9")).toBeLessThan(hrefs.indexOf("/p/bakery-blog"))
})

test("the sidebar lists the same projects, in the same order, as the project switcher", async () => {
  localStorage.removeItem("t12:active-team")
  const teamHome: Home = {
    ...richHome,
    projects: ["shop", "bakery-blog", "loose-one"],
    seen: ["shop", "bakery-blog", "loose-one"],
    teams: [alpha],
    projectTeams: { shop: "alpha", "bakery-blog": "alpha" },
    requests: [...richHome.requests, { ...row, id: "c-9", title: "Planner", fullTitle: "Planner", project: "", draftProject: "bakery-orders", draftTeam: "alpha", now: "Asking", state: "draft", updated: 300 }],
  }
  const view = mountShell("/", operatorUser, ["shop", "bakery-blog", "loose-one"], teamHome)
  const nav = mainNav(view.container)
  const inSidebar = within(nav)
    .getAllByRole("link")
    .map((a) => a.getAttribute("href") ?? "")
    .filter((h) => h.startsWith("/p/") || h === "/c/c-9")
  fireEvent.click(screen.getByRole("button", { name: /All projects. Switch project/ }))
  const items = (await screen.findAllByRole("menuitem")).map((m) => m.querySelector(".font-mono")?.textContent ?? "")
  const names = items.filter((t) => ["bakery-orders", "shop", "bakery-blog", "loose-one"].includes(t))
  expect(names).toEqual(["bakery-orders", "shop", "bakery-blog", "loose-one"])
  expect(inSidebar).toEqual(["/c/c-9", "/p/shop", "/p/bakery-blog", "/p/loose-one"])
  expect(within(nav).getByText("Not in a team")).toBeTruthy()
})
test("a member who is not an Operator sees Usage and still sets up their own connections", () => {
  const view = mountShell("/", viewerUser, [])
  const nav = mainNav(view.container)
  expect(within(nav).getByRole("link", { name: "Usage" }).getAttribute("href")).toBe("/usage")
  expect(within(nav).getByRole("link", { name: "Connections" })).toBeTruthy()
})

test("Team opens a panel in place of the list with Overview, People, Rules, Permissions, and Settings, with a way back", () => {
  localStorage.removeItem("t12:active-team")
  const teamHome: Home = { ...richHome, teams: [alpha], projectTeams: { shop: "alpha", "bakery-blog": "alpha" } }
  const view = mountShell("/", operatorUser, ["bakery-blog", "shop"], teamHome)
  const nav = mainNav(view.container)

  fireEvent.click(within(nav).getByRole("button", { name: "Team" }))
  const panel = within(nav).getByRole("group", { name: "Team" })
  expect(within(panel).getByRole("link", { name: "Overview" }).getAttribute("href")).toBe("/t/alpha")
  expect(within(panel).getByRole("link", { name: "People" }).getAttribute("href")).toBe("/t/alpha/people")
  expect(within(panel).getByRole("link", { name: "Rules" }).getAttribute("href")).toBe("/t/alpha/rules")
  expect(within(panel).getByRole("link", { name: "Permissions" }).getAttribute("href")).toBe("/t/alpha/permissions")
  expect(within(panel).getByRole("link", { name: "Settings" }).getAttribute("href")).toBe("/t/alpha/settings")
  expect(within(panel).queryByRole("link", { name: /Observer/ })).toBeNull()
  expect(within(nav).queryByRole("link", { name: "All projects" })).toBeNull()

  fireEvent.click(within(nav).getByRole("button", { name: /^Back from/ }))
  expect(within(nav).getByRole("link", { name: "All projects" })).toBeTruthy()
  expect(within(nav).queryByRole("group", { name: "Team" })).toBeNull()
})

test("on team pages the Team panel is already open and marks the active tab; Settings stays at root", () => {
  localStorage.removeItem("t12:active-team")
  const teamHome: Home = { ...richHome, teams: [alpha], projectTeams: { shop: "alpha", "bakery-blog": "alpha" } }

  for (const [path, activeLabel] of [
    ["/t/alpha/rules", "Rules"],
    ["/t/alpha/permissions", "Permissions"],
    ["/t/alpha/settings", "Settings"],
  ] as const) {
    const view = mountShell(path, operatorUser, ["shop"], teamHome)
    const nav = mainNav(view.container)
    const panel = within(nav).getByRole("group", { name: "Team" })
    expect(within(panel).getByRole("link", { name: activeLabel }).getAttribute("aria-current")).toBe("page")
    expect(within(panel).getByRole("link", { name: "Overview" }).getAttribute("aria-current")).toBeNull()
    view.unmount()
  }

  const settingsView = mountShell("/settings", operatorUser, ["shop"], teamHome)
  const settingsNav = mainNav(settingsView.container)
  expect(within(settingsNav).getByRole("link", { name: "Settings" }).getAttribute("aria-current")).toBe("page")
  expect(within(settingsNav).queryByRole("group", { name: "Team" })).toBeNull()
  settingsView.unmount()

  const beta = { ...alpha, slug: "beta", name: "Beta" }
  const multiTeamHome: Home = { ...richHome, teams: [alpha, beta], projectTeams: { shop: "alpha" } }
  const betaView = mountShell("/t/beta/settings", operatorUser, ["shop"], multiTeamHome)
  const betaPanel = within(mainNav(betaView.container)).getByRole("group", { name: "Team" })
  expect(within(betaPanel).getByRole("link", { name: "Overview" }).getAttribute("href")).toBe("/t/beta")
  expect(within(betaPanel).getByRole("link", { name: "Settings" }).getAttribute("href")).toBe("/t/beta/settings")
  expect(within(betaPanel).getByRole("link", { name: "Settings" }).getAttribute("aria-current")).toBe("page")
})

test("top bar names the project; the account menu is at the bottom of the sidebar", async () => {
  const home = mountShell("/", operatorUser, ["bakery-blog", "shop"], richHome)
  expect(screen.getByRole("button", { name: /All projects/ })).toBeTruthy()
  expect(screen.queryByRole("navigation", { name: /breadcrumb/i })).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: /All projects/ }))
  fireEvent.click(await screen.findByRole("menuitem", { name: "shop" }))
  expect((await screen.findByTestId("project-route")).textContent).toBe("shop")
  expect(screen.getByRole("button", { name: /Project: shop/ })).toBeTruthy()
  home.unmount()

  const conv = mountShell("/c/c-1/overview", operatorUser, ["bakery-blog", "shop"], richHome)
  expect(screen.getByRole("button", { name: /Project: bakery-blog/ })).toBeTruthy()
  expect(within(mainNav(conv.container)).getByRole("button", { name: "Account menu" })).toBeTruthy()
  expect(screen.getAllByRole("button", { name: "Account menu" })).toHaveLength(1)
})

test("the top bar has no search field and no Client/Factory switch; Find and F open the command menu", async () => {
  const view = mountShell("/", operatorUser, ["shop"], richHome)
  expect(screen.queryByRole("button", { name: "Search projects and conversations" })).toBeNull()
  expect(screen.queryByRole("group", { name: /view|audience|client|factory/i })).toBeNull()

  fireEvent.click(within(mainNav(view.container)).getByRole("button", { name: /Find/ }))
  expect(await screen.findByPlaceholderText("Search projects and conversations…")).toBeTruthy()
  fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" })
})

test("F opens the command menu from anywhere except while typing", async () => {
  mountShell("/", operatorUser, ["shop"], richHome)
  const field = document.body.appendChild(document.createElement("input"))
  field.focus()
  act(() => {
    field.dispatchEvent(new KeyboardEvent("keydown", { key: "f", bubbles: true }))
  })
  expect(useApp.getState().commandOpen).toBe(false)
  field.remove()

  act(() => {
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "f", ctrlKey: true, bubbles: true }))
  })
  expect(useApp.getState().commandOpen).toBe(false)
  act(() => {
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "f", bubbles: true }))
  })
  expect(useApp.getState().commandOpen).toBe(true)
})

test("the shortcuts stay out of the way of typing and of any open modal", () => {
  mountShell("/", operatorUser, ["shop"], richHome)
  const press = (target: EventTarget, init: KeyboardEventInit) =>
    act(() => {
      target.dispatchEvent(new KeyboardEvent("keydown", { bubbles: true, ...init }))
    })

  const field = document.body.appendChild(document.createElement("input"))
  press(field, { key: "k", ctrlKey: true })
  press(field, { key: "k", metaKey: true })
  expect(useApp.getState().commandOpen).toBe(false)
  field.remove()

  const editable = document.body.appendChild(document.createElement("div"))
  Object.defineProperty(editable, "isContentEditable", { value: true })
  press(editable, { key: "f" })
  press(editable, { key: "k", ctrlKey: true })
  expect(useApp.getState().commandOpen).toBe(false)
  editable.remove()

  const modal = document.body.appendChild(document.createElement("div"))
  modal.setAttribute("aria-modal", "true")
  press(document.body, { key: "k", ctrlKey: true })
  press(document.body, { key: "f" })
  expect(useApp.getState().commandOpen).toBe(false)
  modal.removeAttribute("aria-modal")
  modal.setAttribute("role", "dialog")
  press(document.body, { key: "k", metaKey: true })
  press(document.body, { key: "f" })
  expect(useApp.getState().commandOpen).toBe(false)
  modal.remove()

  press(document.body, { key: "k", ctrlKey: true, shiftKey: true })
  expect(useApp.getState().commandOpen).toBe(false)
  press(document.body, { key: "k", ctrlKey: true })
  expect(useApp.getState().commandOpen).toBe(true)
  press(document.body, { key: "k", ctrlKey: true })
  expect(useApp.getState().commandOpen).toBe(false)
})

test("Simple/Detailed is in the top bar, only on pages that honour it, and the choice stays", async () => {
  const home = mountShell("/", operatorUser, ["shop"], richHome)
  expect(screen.queryByRole("navigation", { name: "Level of detail" })).toBeNull()
  home.unmount()

  const first = mountShell("/honours", operatorUser, ["shop"], richHome)
  const header = screen.getByRole("banner")
  const switcher = await within(header).findByRole("navigation", { name: "Level of detail" })
  expect(within(switcher).getByRole("link", { name: "Simple" }).getAttribute("aria-current")).toBe("true")
  expect(screen.getAllByRole("navigation", { name: "Level of detail" })).toHaveLength(1)
  fireEvent.click(within(switcher).getByRole("link", { name: "Detailed" }))
  expect(screen.getByTestId("honours-route").textContent).toBe("true")
  first.unmount()

  mountShell("/honours", operatorUser, ["shop"], richHome)
  expect(screen.getByTestId("honours-route").textContent).toBe("true")
  fireEvent.click(within(await screen.findByRole("navigation", { name: "Level of detail" })).getByRole("link", { name: "Simple" }))
  expect(screen.getByTestId("honours-route").textContent).toBe("false")
})

test("inside a project the list is the project's sections; its conversations are one drill-in away, with row actions in a menu", async () => {
  const adminHome: Home = {
    ...richHome,
    projectStats: [{ name: "shop", role: "admin", requests: 2, active: 2, healthy: true }],
  }
  const view = mountShell("/p/shop", operatorUser, ["bakery-blog", "shop"], adminHome)
  const nav = mainNav(view.container)

  const sections: [string, string][] = [
    ["Overview", "/p/shop"],
    ["Board", "/p/shop/board"],
    ["Deployment", "/p/shop/deployments"],
    ["CI", "/p/shop/ci"],
    ["Logs", "/p/shop/logs"],
    ["Analytics", "/p/shop/analytics"],
    ["Environment Variables", "/p/shop/env"],
    ["Storage", "/p/shop/storage"],
    ["Usage", "/p/shop/usage"],
  ]
  for (const [name, href] of sections) {
    expect(within(nav).getByRole("link", { name }).getAttribute("href")).toBe(href)
  }
  expect(within(nav).getByRole("link", { name: "Overview" }).getAttribute("aria-current")).toBe("page")
  expect(within(nav).queryByRole("link", { name: "All projects" })).toBeNull()
  expect(within(nav).queryByRole("link", { name: "Fix checkout tax" })).toBeNull()
  expect(within(nav).getByRole("link", { name: "New conversation" }).getAttribute("href")).toBe("/?project=shop")

  fireEvent.click(within(nav).getByRole("button", { name: "Conversations" }))
  const panel = within(nav).getByRole("group", { name: "Conversations" })
  expect(within(panel).getByRole("link", { name: "Fix checkout tax" }).getAttribute("href")).toBe("/c/c-2/overview")
  expect(within(panel).queryByRole("link", { name: "Add sourdough menu" })).toBeNull()
  const labels = within(panel).getAllByRole("link").map((a) => a.textContent)
  expect(labels.indexOf("Gift cards")).toBeLessThan(labels.indexOf("Fix checkout tax"))
  expect(within(nav).queryByRole("link", { name: "Board" })).toBeNull()

  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  fireEvent.click(within(panel).getByRole("button", { name: "More actions for Fix checkout tax" }))
  expect(screen.queryByRole("menuitem", { name: "Archive" })).toBeNull()
  await act(async () => {
    fireEvent.click(await screen.findByRole("menuitem", { name: "Stop the factory" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/c-2/stop", {})

  fireEvent.click(within(panel).getByRole("button", { name: "More actions for Gift cards" }))
  await act(async () => {
    fireEvent.click(await screen.findByRole("menuitem", { name: "Archive" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/c-3/archive", { archived: "1" })

  fireEvent.click(within(panel).getByRole("button", { name: "More actions for Gift cards" }))
  await act(async () => {
    fireEvent.click(await screen.findByRole("menuitem", { name: "Unpin" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/c-3/pin", { pinned: "0" })

  fireEvent.click(within(panel).getByRole("button", { name: /Archived \(1\)/ }))
  await act(async () => {
    fireEvent.click(within(panel).getByRole("button", { name: "Restore Old banner" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/c-4/archive", { archived: "0" })

  fireEvent.click(within(nav).getByRole("button", { name: /^Back from/ }))
  expect(within(nav).getByRole("link", { name: "Board" })).toBeTruthy()

  fireEvent.click(within(nav).getByRole("button", { name: "Settings" }))
  const settings = within(nav).getByRole("group", { name: "Project settings" })
  const pages = within(settings).getAllByRole("link").map((a) => [a.textContent, a.getAttribute("href")])
  expect(pages).toEqual([
    ["General", "/p/shop/settings/general"],
    ["Preferences", "/p/shop/settings/preferences"],
    ["Rules", "/p/shop/settings/rules"],
    ["Access", "/p/shop/settings/access"],
    ["Danger zone", "/p/shop/settings/danger"],
  ])
  fireEvent.click(within(nav).getByRole("button", { name: /^Back from/ }))
  expect(within(nav).getByRole("link", { name: "Board" })).toBeTruthy()
})

test("a client sees only what they paid for in a project; the factory's roles see every section", () => {
  const teamHome = (role: TeamRole): Home => ({ ...richHome, teams: [{ ...alpha, role }], projectTeams: { shop: "alpha", "bakery-blog": "alpha" } })
  const hidden = ["CI", "Logs", "Analytics", "Environment Variables", "Storage", "Usage", "Settings"]

  localStorage.removeItem("t12:active-team")
  const client = mountShell("/p/shop", viewerUser, ["bakery-blog", "shop"], teamHome("client"))
  const clientNav = mainNav(client.container)
  const shown = within(clientNav).getAllByRole("link").map((a) => a.textContent)
  for (const name of ["Overview", "Board", "Deployment"]) expect(within(clientNav).getByRole("link", { name })).toBeTruthy()
  expect(within(clientNav).getByRole("button", { name: "Conversations" })).toBeTruthy()
  for (const name of hidden) expect(shown).not.toContain(name)
  expect(within(clientNav).queryByRole("button", { name: "Settings" })).toBeNull()
  client.unmount()

  for (const [user, role] of [[viewerUser, "developer"], [viewerUser, "pm"], [operatorUser, "admin"]] as const) {
    const view = mountShell("/p/shop", user, ["bakery-blog", "shop"], teamHome(role))
    const nav = mainNav(view.container)
    for (const name of hidden.filter((n) => n !== "Settings")) expect(within(nav).getByRole("link", { name })).toBeTruthy()
    expect(within(nav).getByRole("button", { name: "Settings" })).toBeTruthy()
    view.unmount()
  }
})

test("the team switcher, Find and New conversation are the same in every scope and panel", () => {
  for (const [route, href] of [["/", "/"], ["/p/shop", "/?project=shop"], ["/c/c-2", "/?project=shop"], ["/c/c-1/evidence/plan", "/?project=bakery-blog"], ["/c/c-9", "/"]] as const) {
    const view = mountShell(route, operatorUser, ["bakery-blog", "shop"], draftHome)
    const nav = mainNav(view.container)
    expect(within(nav).getAllByRole("button", { name: /Find/ })).toHaveLength(1)
    expect(within(nav).getByRole("button", { name: "Create team" })).toBeTruthy()
    expect(within(nav).getByRole("link", { name: "New conversation" }).getAttribute("href")).toBe(href)
    view.unmount()
  }
})

test("a drill-in slides in while the list drifts left, Back reverses it, and only the current panel is left once it has settled", async () => {
  const view = mountShell("/p/shop", operatorUser, ["bakery-blog", "shop"], richHome)
  const nav = mainNav(view.container)
  expect(nav.querySelector("[data-leaving]")).toBeNull()

  fireEvent.click(within(nav).getByRole("button", { name: "Conversations" }))
  const entering = nav.querySelector("[data-current]") as HTMLElement
  expect(entering.className).toContain("slide-in-from-right")
  const covered = nav.querySelector("[data-leaving]") as HTMLElement
  expect(covered.hasAttribute("inert")).toBe(true)
  expect(covered.getAttribute("aria-hidden")).toBe("true")
  expect(covered.className).toContain("slide-out-to-left")
  expect(entering.closest("[data-slot=sidebar-header]")).toBeNull()
  await waitFor(() => expect(nav.querySelector("[data-leaving]")).toBeNull(), { timeout: 1000 })
  expect(document.activeElement?.getAttribute("aria-label")).toBe("Back from Conversations")

  fireEvent.click(within(nav).getByRole("button", { name: "Back from Conversations" }))
  expect((nav.querySelector("[data-leaving]") as HTMLElement).className).toContain("slide-out-to-right")
  expect((nav.querySelector("[data-current]") as HTMLElement).className).toContain("slide-in-from-left")
  await waitFor(() => expect(nav.querySelector("[data-leaving]")).toBeNull(), { timeout: 1000 })
})

test("a panel swap slides forward when going deeper and back when going up, and the panel you leave is inert until it is gone", async () => {
  const view = mountShell("/p/shop", operatorUser, ["bakery-blog", "shop"], richHome)
  const nav = mainNav(view.container)
  const stage = () => nav.querySelector("[data-panel-stage]") as HTMLElement
  expect(stage().dataset.direction).toBe("none")

  const drill = within(nav).getByRole("button", { name: "Conversations" })
  drill.focus()
  fireEvent.click(drill)
  expect(stage().dataset.direction).toBe("forward")
  const leaving = stage().querySelector("[data-leaving]") as HTMLElement
  expect(leaving.getAttribute("aria-hidden")).toBe("true")
  expect(leaving.hasAttribute("inert")).toBe(true)
  expect(leaving.className).toContain("slide-out-to-left")
  expect(stage().querySelector("[data-current]")?.className).toContain("slide-in-from-right")
  expect(document.activeElement?.getAttribute("aria-label")).toBe("Back from Conversations")

  await new Promise((r) => setTimeout(r, 260))
  expect(stage().querySelector("[data-leaving]")).toBeNull()

  fireEvent.click(within(nav).getByRole("button", { name: "Back from Conversations" }))
  expect(stage().dataset.direction).toBe("back")
  expect(stage().querySelector("[data-leaving]")?.className).toContain("slide-out-to-right")
  expect(document.activeElement?.textContent).toContain("Conversations")
  expect(document.activeElement?.hasAttribute("data-drill")).toBe(true)
})

test("moving at the same depth, or collapsing the rail, does not animate", () => {
  const view = mountShell("/p/shop", operatorUser, ["bakery-blog", "shop"], richHome)
  const nav = mainNav(view.container)
  const stage = () => nav.querySelector("[data-panel-stage]") as HTMLElement
  fireEvent.click(within(nav).getByRole("button", { name: "Collapse sidebar" }))
  expect(stage().dataset.direction).toBe("none")
  expect(stage().querySelector("[data-leaving]")).toBeNull()
})

test("a conversation is one more panel: its title is the back button, its pages are rows, Evidence and Settings go one deeper", async () => {
  const view = mountShell("/c/c-2", operatorUser, ["bakery-blog", "shop"], richHome)
  const nav = mainNav(view.container)

  const back = within(nav).getByRole("button", { name: "Back from Fix checkout tax" })
  expect(back.textContent).toContain("Fix checkout tax")
  expect(within(nav).getByRole("link", { name: "Overview" }).getAttribute("href")).toBe("/c/c-2/overview")
  expect(within(nav).getByRole("link", { name: "Conversation" }).getAttribute("aria-current")).toBe("page")
  expect(within(nav).getByRole("link", { name: "Sign-off" }).getAttribute("href")).toBe("/c/c-2/signoff")
  expect(within(nav).getByRole("button", { name: "Evidence" })).toBeTruthy()
  expect(within(nav).getByRole("button", { name: "Settings" })).toBeTruthy()
  expect(within(nav).queryByRole("link", { name: "Gift cards" })).toBeNull()
  expect(within(nav).getByRole("button", { name: "More actions for Fix checkout tax" })).toBeTruthy()
  expect(nav.querySelector(".racing-line")).toBeNull()

  fireEvent.click(within(nav).getByRole("button", { name: "Back from Fix checkout tax" }))
  expect(within(nav).getByRole("group", { name: "Conversations" })).toBeTruthy()
  expect(within(nav).getByRole("link", { name: "Gift cards" })).toBeTruthy()
  fireEvent.click(within(nav).getByRole("button", { name: "Back from Conversations" }))
  expect(within(nav).getByRole("link", { name: "Deployment" }).getAttribute("href")).toBe("/p/shop/deployments")
})
test("Evidence and the conversation's Settings are panels of their own, with the same header and rows", () => {
  const evidence = mountShell("/c/c-1/evidence/decisions", operatorUser, ["bakery-blog", "shop"], richHome)
  const evidenceNav = mainNav(evidence.container)
  const expected: [string, string][] = [
    ["Questions", "/c/c-1/evidence/questions"],
    ["Decisions", "/c/c-1/evidence/decisions"],
    ["Plan", "/c/c-1/evidence/plan"],
    ["Factory", "/c/c-1/evidence/factory"],
    ["Logs", "/c/c-1/evidence/logs"],
  ]
  for (const [name, href] of expected) {
    expect(within(evidenceNav).getByRole("link", { name }).getAttribute("href")).toBe(href)
  }
  expect(within(evidenceNav).getByRole("link", { name: "Decisions" }).getAttribute("aria-current")).toBe("page")
  expect(within(evidenceNav).getByRole("button", { name: "Back from Evidence" })).toBeTruthy()
  expect(within(evidenceNav).queryByRole("link", { name: "Sign-off" })).toBeNull()
  fireEvent.click(within(evidenceNav).getByRole("button", { name: "Back from Evidence" }))
  expect(within(evidenceNav).getByRole("link", { name: "Sign-off" })).toBeTruthy()
  fireEvent.click(screen.getByRole("link", { name: "Filter this page" }))
  expect(within(evidenceNav).getByRole("link", { name: "Sign-off" })).toBeTruthy()
  fireEvent.click(within(evidenceNav).getByRole("link", { name: "Overview" }))
  fireEvent.click(screen.getByRole("link", { name: "Open decisions from the page" }))
  expect(within(evidenceNav).getByRole("button", { name: "Back from Evidence" })).toBeTruthy()
  evidence.unmount()

  const settings = mountShell("/c/c-1/settings/actions", operatorUser, ["bakery-blog", "shop"], richHome)
  const settingsNav = mainNav(settings.container)
  expect(within(settingsNav).getByRole("link", { name: "General" }).getAttribute("href")).toBe("/c/c-1/settings/general")
  expect(within(settingsNav).getByRole("link", { name: "Actions" }).getAttribute("aria-current")).toBe("page")
  expect(within(settingsNav).getByRole("link", { name: "Preferences" }).getAttribute("href")).toBe("/c/c-1/settings/preferences")
  expect(within(settingsNav).queryByRole("link", { name: "Questions" })).toBeNull()
})
test("moving from the workspace to a project to a conversation swaps the panel in place", async () => {
  const view = mountShell("/", operatorUser, ["bakery-blog", "shop"], richHome)
  const nav = mainNav(view.container)

  fireEvent.click(within(nav).getByRole("link", { name: "shop" }))
  expect((await screen.findByTestId("project-route")).textContent).toBe("shop")
  expect(await within(nav).findByRole("link", { name: "Deployment" })).toBeTruthy()

  fireEvent.click(within(nav).getByRole("button", { name: "Conversations" }))
  fireEvent.click(within(nav).getByRole("link", { name: "Fix checkout tax" }))
  expect((await screen.findByTestId("conv-route")).textContent).toBe("c-2")
  expect(await within(nav).findByRole("link", { name: "Sign-off" })).toBeTruthy()
  expect(within(nav).getByRole("button", { name: "Back from Fix checkout tax" })).toBeTruthy()
})

test("a conversation opens on Overview once it is under way, on the Conversation page while it is new", () => {
  const asking: Home = { ...richHome, requests: [...richHome.requests, { ...row, id: "c-5", title: "Wishlist page", fullTitle: "Wishlist page", project: "shop", now: "Asking", state: "asking", updated: 400 }] }
  const view = mountShell("/p/shop", operatorUser, ["bakery-blog", "shop"], asking)
  const nav = mainNav(view.container)
  fireEvent.click(within(nav).getByRole("button", { name: /^Conversations/ }))
  const panel = within(nav).getByRole("group", { name: "Conversations" })
  expect(within(panel).getByRole("link", { name: "Fix checkout tax" }).getAttribute("href")).toBe("/c/c-2/overview")
  expect(within(panel).getByRole("link", { name: /^Wishlist page/ }).getAttribute("href")).toBe("/c/c-5")
})

for (const [stage, state, path] of [["under way", "building", "/c/c-2/overview"], ["new", "asking", "/c/c-2"]] as const) {
  test(`from the project, the conversations list and the ${stage} conversation you are on opens its pages again`, () => {
    const home: Home = { ...richHome, requests: richHome.requests.map((r) => (r.id === "c-2" ? { ...r, state } : r)) }
    const view = mountShell(path, operatorUser, ["bakery-blog", "shop"], home)
    const nav = mainNav(view.container)

    fireEvent.click(within(nav).getByRole("button", { name: "Back from Fix checkout tax" }))
    fireEvent.click(within(nav).getByRole("button", { name: "Back from Conversations" }))
    fireEvent.click(within(nav).getByRole("button", { name: "Conversations" }))
    fireEvent.click(within(nav).getByRole("link", { name: "Fix checkout tax" }))

    expect(within(nav).getByRole("group", { name: "Conversation" })).toBeTruthy()
    expect(within(nav).getByRole("link", { name: "Sign-off" }).getAttribute("href")).toBe("/c/c-2/signoff")
  })
}
const needsHome: Home = {
  ...richHome,
  inbox: [{ request: "c-1", title: "Add sourdough menu", what: "Waiting for your OK", kind: "signoff", lane: "L1" }],
}

test("what waits on you shows as a count on All projects, on Conversations in the project, and beside the conversation", async () => {
  const team = mountShell("/", operatorUser, ["bakery-blog", "shop"], needsHome)
  const all = within(mainNav(team.container)).getByRole("link", { name: /^All projects/ })
  expect(all.textContent).toContain("1")
  expect(within(all).getByText("waiting on you")).toBeTruthy()
  team.unmount()

  const view = mountShell("/p/bakery-blog", operatorUser, ["bakery-blog", "shop"], needsHome)
  const nav = mainNav(view.container)
  const drill = within(nav).getByRole("button", { name: /^Conversations/ })
  expect(within(drill).getByText("waiting on you")).toBeTruthy()
  fireEvent.click(drill)
  expect(within(nav).getByRole("link", { name: /Add sourdough menu/ }).textContent).toContain("Waiting for your OK")
})

const draftHome: Home = {
  ...richHome,
  requests: [...richHome.requests, { ...row, id: "c-9", title: "Bakery orders planner", fullTitle: "Bakery orders planner", project: "", draftProject: "bakery-orders", now: "Asking", state: "draft", updated: 300 }],
}

test("a draft project is a row of the team's project list, marked as a draft", async () => {
  const view = mountShell("/", operatorUser, ["bakery-blog", "shop"], draftHome)
  const nav = mainNav(view.container)

  const draft = within(nav).getByRole("link", { name: /bakery-orders/ })
  expect(draft.getAttribute("href")).toBe("/c/c-9")
  expect(within(draft).getByText("Draft")).toBeTruthy()
  expect(within(nav).getByText("Projects")).toBeTruthy()
  expect(within(nav).queryByRole("link", { name: "Bakery orders planner" })).toBeNull()
})
test("a draft project opens the same project panel as a real one, with the sections that need a repository greyed out in the same order", async () => {
  const draftView = mountShell("/c/c-9", operatorUser, ["bakery-blog", "shop"], draftHome)
  const draftNav = mainNav(draftView.container)
  const trigger = screen.getByRole("button", { name: /Draft project: bakery-orders/ })
  expect(trigger.textContent).toContain("bakery-orders")
  expect(trigger.textContent).toContain("Draft")
  fireEvent.click(within(draftNav).getByRole("button", { name: "Back from Bakery orders planner" }))
  fireEvent.click(within(draftNav).getByRole("button", { name: "Back from Conversations" }))

  const sections = ["Overview", "Conversations", "Board", "Deployment", "CI", "Logs", "Analytics", "Environment Variables", "Storage", "Usage", "Settings"]
  const order = (nav: HTMLElement) =>
    [...nav.querySelectorAll("a[href], button, span[role=link]")]
      .map((e) => (e.getAttribute("aria-label") ?? e.textContent ?? "").replace(/\. Available once.*/, "").trim())
      .filter((t) => sections.includes(t))
  const draftOrder = order(draftNav)
  expect(draftOrder).toEqual(sections)
  for (const name of ["Overview", "Board", "Deployment", "CI", "Logs", "Analytics", "Environment Variables", "Storage", "Usage", "Settings"]) {
    const row = within(draftNav).getByRole("link", { name: new RegExp(`^${name}\\.`) })
    expect(row.getAttribute("aria-disabled")).toBe("true")
    expect(row.getAttribute("aria-label")).toContain("Available once the project is confirmed")
  }
  expect(within(draftNav).getByRole("button", { name: "Conversations" })).toBeTruthy()
  expect(within(draftNav).getByRole("link", { name: "New conversation" }).getAttribute("href")).toBe("/")
  draftView.unmount()

  const realView = mountShell("/p/shop", operatorUser, ["bakery-blog", "shop"], richHome)
  expect(order(mainNav(realView.container))).toEqual(sections)
  realView.unmount()

  const confirmed = mountShell("/c/c-9", operatorUser, ["bakery-blog", "shop"], draftHome)
  const confirmedNav = mainNav(confirmed.container)
  const next: Home = {
    ...draftHome,
    projects: ["bakery-blog", "shop", "bakery-orders"],
    seen: ["bakery-blog", "shop", "bakery-orders"],
    requests: draftHome.requests.map((r) => (r.id === "c-9" ? { ...r, project: "bakery-orders", draftProject: undefined } : r)),
  }
  act(() => {
    useApp.setState({ home: next, homeAt: Date.now(), seen: next.seen, seenSeq: 2 })
  })
  expect(screen.getByRole("button", { name: /^Project: bakery-orders/ })).toBeTruthy()
  expect(screen.queryByRole("button", { name: /Draft project/ })).toBeNull()
  expect(within(confirmedNav).queryByText("Draft")).toBeNull()
  expect(within(confirmedNav).getByRole("button", { name: "Back from Bakery orders planner" })).toBeTruthy()
})
test("collapsed to icons the rail keeps names for every row, and a drill-in row opens the sidebar", async () => {
  const view = mountShell("/p/shop", operatorUser, ["bakery-blog", "shop"], richHome)
  const nav = mainNav(view.container)

  fireEvent.click(within(nav).getByRole("button", { name: "Collapse sidebar" }))
  expect(await within(nav).findByRole("link", { name: "Board" })).toBeTruthy()
  expect(within(nav).getByRole("link", { name: "Board" }).getAttribute("aria-label")).toBe("Board")
  expect(within(nav).getByRole("link", { name: "New conversation" }).getAttribute("aria-label")).toBe("New conversation")

  fireEvent.click(within(nav).getByRole("button", { name: "Conversations" }))
  expect(await within(nav).findByRole("group", { name: "Conversations" })).toBeTruthy()
})

test("collapsing the sidebar inside a conversation keeps the conversation rail instead of switching back to the project rail", async () => {
  const view = mountShell("/c/c-2", operatorUser, ["bakery-blog", "shop"], richHome)
  const nav = mainNav(view.container)

  fireEvent.click(within(nav).getByRole("button", { name: "Collapse sidebar" }))
  expect(await within(nav).findByRole("link", { name: "Conversation" })).toBeTruthy()
  expect(within(nav).getByRole("link", { name: "Overview" }).getAttribute("href")).toBe("/c/c-2/overview")
  expect(within(nav).getByRole("link", { name: "Sign-off" }).getAttribute("href")).toBe("/c/c-2/signoff")
  expect(within(nav).getByRole("button", { name: "Evidence" })).toBeTruthy()
  expect(within(nav).getByRole("button", { name: "Settings" })).toBeTruthy()
  expect(within(nav).queryByRole("link", { name: "Board" })).toBeNull()
  expect(within(nav).queryByRole("link", { name: "Deployment" })).toBeNull()

  fireEvent.click(within(nav).getByRole("button", { name: "Evidence" }))
  expect(await within(nav).findByRole("group", { name: "Evidence" })).toBeTruthy()
})

test("navigates from the mobile sidebar drawer and closes it on selection", async () => {
  Object.defineProperty(window, "innerWidth", { configurable: true, writable: true, value: 375 })
  window.matchMedia = ((query: string) => ({
    matches: query.includes("1023px"),
    media: query,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  })) as unknown as typeof window.matchMedia

  mountShell("/")
  fireEvent.click(await screen.findByRole("button", { name: "Open menu" }))

  fireEvent.click(await screen.findByRole("link", { name: "All projects" }))

  expect((await screen.findByTestId("projects-route")).textContent).toBe("All projects")
  expect(screen.queryByRole("dialog")).toBeNull()
})

test("at 939px width hides desktop sidebar and still renders Open menu trigger without lg:hidden, while desktop keeps sidebar visible", async () => {
  Object.defineProperty(window, "innerWidth", { configurable: true, writable: true, value: 939 })
  window.matchMedia = ((query: string) => ({
    matches: query.includes("1023px"),
    media: query,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  })) as unknown as typeof window.matchMedia

  const mobileView = mountShell("/")
  const openBtn = await screen.findByRole("button", { name: "Open menu" })
  expect(openBtn.className).not.toContain("lg:hidden")
  expect(mobileView.container.querySelector('[data-slot="sidebar-container"]')).toBeNull()

  fireEvent.click(openBtn)
  expect(await screen.findByRole("link", { name: "Observer" })).toBeTruthy()
  mobileView.unmount()

  Object.defineProperty(window, "innerWidth", { configurable: true, writable: true, value: 1280 })
  window.matchMedia = ((query: string) => ({
    matches: false,
    media: query,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  })) as unknown as typeof window.matchMedia

  const desktopView = mountShell("/")
  const sidebarContainer = desktopView.container.querySelector('[data-slot="sidebar-container"]') as HTMLElement
  expect(sidebarContainer).toBeTruthy()
  expect(sidebarContainer.className).toContain("flex")
  expect(sidebarContainer.className).not.toContain("hidden")
  expect(screen.queryByRole("button", { name: "Open menu" })).toBeNull()
})

test("command palette searches projects and conversations", async () => {
  mountShell("/", operatorUser, ["bakery-blog", "shop"], richHome)

  act(() => {
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "k", ctrlKey: true, bubbles: true }))
  })

  fireEvent.click(await screen.findByRole("option", { name: /Fix checkout tax/ }))
  expect((await screen.findByTestId("conv-route")).textContent).toBe("c-2")

  act(() => {
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "k", ctrlKey: true, bubbles: true }))
  })
  fireEvent.click(await screen.findByRole("option", { name: "shop" }))
  expect((await screen.findByTestId("project-route")).textContent).toBe("shop")
})

test("renders top-right notification bell and controls inbox and bug bash notifications", async () => {
  const homeWithNotifications: Home = {
    ...emptyHome,
    projects: ["shop"],
    seen: ["shop"],
    inbox: [{ request: "c-101", title: "Add checkout", what: "Needs your OK", kind: "part", lane: "L1" }],
    testing: ["c-202"],
  }
  useApp.setState({
    session: operatorUser,
    home: homeWithNotifications,
    homeAt: Date.now(),
    seen: ["shop"],
    seenSeq: 1,
  })
  stubApi(homeWithNotifications, ["shop"])

  render(
    <MemoryRouter initialEntries={["/"]}>
      <Routes>
        <Route element={<AppShell user={operatorUser} />}>
          <Route path="/" element={<div data-testid="home-route">Home</div>} />
          <Route path="/c/:id/signoff" element={<div data-testid="signoff-route">Sign-off</div>} />
          <Route path="/c/:id/bugbash" element={<div data-testid="bugbash-route">Bugbash</div>} />
        </Route>
      </Routes>
    </MemoryRouter>,
  )

  const bell = await screen.findByRole("button", { name: /Notifications \(2 unread\)/ })
  fireEvent.click(bell)

  expect(await screen.findByText("Needs your OK")).toBeTruthy()
  expect(screen.getByText("Help test c-202")).toBeTruthy()

  fireEvent.click(screen.getByRole("tab", { name: "Bug bash (1)" }))
  expect(screen.queryByText("Needs your OK")).toBeNull()
  expect(screen.getByText("Help test c-202")).toBeTruthy()

  fireEvent.click(screen.getByRole("tab", { name: "Needs you (1)" }))
  expect(screen.getByText("Needs your OK")).toBeTruthy()

  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Mark Needs your OK as read" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/notifications/state", {
    action: "read",
    id: "inbox:c-101:Needs your OK",
  })

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Mark Needs your OK as unread" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/notifications/state", {
    action: "unread",
    id: "inbox:c-101:Needs your OK",
  })

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Remove Needs your OK notification" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/notifications/state", {
    action: "remove",
    id: "inbox:c-101:Needs your OK",
  })

  fireEvent.click(screen.getByRole("tab", { name: /^All/ }))
  fireEvent.click(screen.getByText("Help test c-202"))
  expect((await screen.findByTestId("bugbash-route")).textContent).toBe("Bugbash")
})

test("the account menu at the bottom of the sidebar holds the theme switch; no factory mode switch", async () => {
  const view = mountShell("/", operatorUser, ["bakery-blog", "shop"], richHome)

  expect(screen.queryByRole("button", { name: /Factory mode:|Conversation permission:/ })).toBeNull()
  const nav = mainNav(view.container)
  expect(within(nav).queryByRole("group", { name: "Theme" })).toBeNull()

  fireEvent.click(within(nav).getByRole("button", { name: "Account menu" }))
  const themeGroup = await screen.findByRole("group", { name: "Theme" })
  fireEvent.click(within(themeGroup).getByRole("button", { name: "Dark" }))
  expect(useApp.getState().themePref).toBe("dark")
  expect(screen.queryByRole("menuitem", { name: "Observer profile" })).toBeNull()
  expect(screen.queryByRole("menuitem", { name: "Connections" })).toBeNull()
  expect(screen.getByRole("menuitem", { name: "Your profile" })).toBeTruthy()
})

const beta = { slug: "beta", name: "Beta", role: "developer" as const, caps: { run: true, answer: true, notes: true, signOff: true, manage: false }, canManage: false, memberCount: 2, projectCount: 1, projects: ["bakery-blog"] }

test("the team switcher has no All Teams option and always has a team selected", async () => {
  localStorage.removeItem("t12:active-team")
  const teamHome: Home = {
    ...emptyHome,
    projects: ["shop", "bakery-blog", "loose-one"],
    seen: ["shop", "bakery-blog", "loose-one"],
    teams: [alpha, beta],
    projectTeams: { shop: "alpha", "bakery-blog": "beta" },
  }
  const view = mountShell("/projects", operatorUser, ["shop", "bakery-blog", "loose-one"], teamHome)
  const nav = mainNav(view.container)

  expect(within(nav).getByRole("button", { name: "Switch team workspace" }).textContent).toContain("Alpha")
  fireEvent.click(within(nav).getByRole("button", { name: "Switch team workspace" }))
  expect(screen.queryByRole("menuitem", { name: /All Teams/ })).toBeNull()
  fireEvent.click(await screen.findByRole("menuitem", { name: /Beta/ }))
  expect(localStorage.getItem("t12:active-team")).toBe("beta")
  expect(screen.getByTestId("projects-route")).toBeTruthy()
  expect(screen.queryByTestId("team-route")).toBeNull()
})

test.each([
  { path: "/c/c-9/evidence/decisions?view=detailed", route: "home-route", text: "Home" },
  { path: "/p/shop/deployments", route: "home-route", text: "Home" },
  { path: "/t/alpha/people?view=detailed", route: "team-route", text: "/t/beta/people?view=detailed" },
])("switching teams from $path lands on $text", async ({ path, route, text }) => {
  localStorage.removeItem("t12:active-team")
  const home: Home = { ...draftHome, teams: [alpha, beta], requests: draftHome.requests.map((r) => r.id === "c-9" ? { ...r, draftTeam: "alpha" } : r) }
  const view = mountShell(path, operatorUser, ["shop", "bakery-blog"], home)
  fireEvent.click(within(mainNav(view.container)).getByRole("button", { name: "Switch team workspace" }))
  fireEvent.click(await screen.findByRole("menuitem", { name: /Beta/ }))
  expect((await screen.findByTestId(route)).textContent).toBe(text)
  expect(localStorage.getItem("t12:active-team")).toBe("beta")
})

test("with no team the switcher offers Create team", () => {
  localStorage.removeItem("t12:active-team")
  const view = mountShell("/", operatorUser, ["shop", "loose-one"])
  const nav = mainNav(view.container)
  expect(within(nav).getByRole("button", { name: "Create team" })).toBeTruthy()
  expect(within(nav).queryByRole("button", { name: "Switch team workspace" })).toBeNull()
})

test("a paused conversation is not counted as waiting on you anywhere, and says Paused beside its name", () => {
  const line = "No answer in 1 day, so the factory stopped."
  const pausedHome: Home = { ...richHome, requests: richHome.requests.map((r) => (r.id === "c-1" ? { ...r, state: "blocked", now: line, waitPaused: true } : r)) }
  const team = mountShell("/", operatorUser, ["bakery-blog", "shop"], pausedHome)
  expect(within(mainNav(team.container)).queryByText("waiting on you")).toBeNull()
  team.unmount()

  const view = mountShell("/p/bakery-blog", operatorUser, ["bakery-blog", "shop"], pausedHome)
  const nav = mainNav(view.container)
  const drill = within(nav).getByRole("button", { name: /^Conversations/ })
  expect(within(drill).queryByText("waiting on you")).toBeNull()
  fireEvent.click(drill)
  expect(within(nav).getByRole("link", { name: /Add sourdough menu/ }).textContent).toContain("Paused")
})

test("top-bar Usage icon renders for everyone, loads lazily, and opens an in-page popover over the project page", async () => {
  const viewer = mountShell("/p/shop", viewerUser, ["bakery-blog", "shop"], richHome)
  expect(within(screen.getByRole("banner")).getByRole("button", { name: "Usage" })).toBeTruthy()
  viewer.unmount()

  useApp.setState({ session: operatorUser, home: richHome, homeAt: Date.now(), seen: ["bakery-blog", "shop"], seenSeq: 1 })
  const scorecardCalls: string[] = []
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path.startsWith("/api/scorecard")) {
      scorecardCalls.push(path)
      return {
        days: 30,
        detailed: false,
        from: 1700000000,
        to: 1702592000,
        requests: 2,
        released: 1,
        merged: 2,
        questions: 0,
        criteriaMet: 0,
        criteriaTotal: 0,
        foundDefects: 0,
        escapedDefects: 0,
        catchRate: null,
        advisorySlop: 0,
        tokens: 12000,
        usd: 0.12,
        seconds: 45,
        roles: [],
        teamRoles: [],
        contributors: [],
        escalated: [],
        outcomes: [],
        proposals: [],
        proposalErrors: [],
        byDay: [],
      } as never
    }
    if (path === "/api/home") return richHome as never
    if (path === "/api/projects") return { seen: ["bakery-blog", "shop"] } as never
    if (path === "/api/observer") return observerOff as never
    if (path === "/api/approvals") return { pending: [], recent: [] } as never
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })

  render(
    <MemoryRouter initialEntries={["/p/shop"]}>
      <Routes>
        <Route element={<AppShell user={operatorUser} />}>
          <Route path="/p/:project/*" element={<ProjectRouteProbe />} />
        </Route>
      </Routes>
    </MemoryRouter>,
  )

  const usageBtn = within(screen.getByRole("banner")).getByRole("button", { name: "Usage" })
  expect(scorecardCalls).toEqual([])

  fireEvent.click(usageBtn)
  expect(await screen.findByRole("heading", { name: "Database" })).toBeTruthy()
  expect(scorecardCalls).toEqual(["/api/scorecard?days=30"])
  expect(screen.getByTestId("project-route").textContent).toBe("shop")
})

test("#main clears its bottom scroll padding when hosting a fill-height page like Conversation", async () => {
  vi.spyOn(api, "get").mockImplementation(async (path) => {
    if (path === "/api/home") return richHome as never
    if (path === "/api/projects") return { seen: [] } as never
    if (path === "/api/observer") return observerOff as never
    if (path === "/api/approvals") return { pending: [], recent: [] } as never
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })

  render(
    <MemoryRouter initialEntries={["/c/r-1"]}>
      <Routes>
        <Route element={<AppShell user={operatorUser} />}>
          <Route path="/c/:id" element={<div data-fill-page="">Chat</div>} />
        </Route>
      </Routes>
    </MemoryRouter>,
  )

  const main = document.getElementById("main")
  expect(main).toBeTruthy()
  expect(main?.className).toContain("has-[[data-fill-page]]:pb-0")
})
