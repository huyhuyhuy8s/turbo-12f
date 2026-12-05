import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import type { ConversationPage, QuestionEntry } from "@/api/types"
import { PlanView } from "@/components/evidence/plan"
import { ConversationTab } from "@/pages/conversation"

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

const conversation: ConversationPage = {
  id: "r1",
  project: "shop",
  access: { editor: true, acceptor: true, run: true, signOff: true, manage: true },
  detailed: false,
  title: "Add a basket",
  fullTitle: "Add a basket",
  now: "Talking it through",
  state: "Waiting its turn",
  busy: false,
  failed: "",
  messages: [{ from: "factory", text: "What should the basket hold?", turn: 1, writer: "", ts: 0 }],
  pending: false,
  gate: { open: false, reason: "Answer the question first." },
  canDecide: false,
  hasSuggestions: false,
  confirmed: "",
  plain: null,
  needsName: false,
  draft: null,
  job: "",
  working: false,
  paused: null,
  stopped: null,
  bound: false,
  building: false,
  preview: { running: false, url: "", other: "", failed: "" },
  lanes: [],
  recent: [],
  release: { state: "none", standing: "", reasons: [] },
  releaseActions: { canSignOff: false, canHold: false, canRelease: false },
}

function renderConversation(page: ConversationPage = conversation, laneQuestions: QuestionEntry[] = []) {
  Element.prototype.scrollIntoView = () => undefined
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
  vi.spyOn(URL, "createObjectURL").mockImplementation(() => "blob:conv-preview")
  vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => undefined)
  vi.spyOn(api, "get").mockImplementation(((path: string) => {
    if (path === "/api/approvals") {
      return Promise.resolve({ pending: [], recent: [] })
    }
    if (path === "/api/c/r1/questions") {
      return Promise.resolve({ questions: laneQuestions })
    }
    if (path === "/api/github/owners") {
      return Promise.resolve({ login: "huyhuyhuy8s", login_ready: true, install_url: "", orgs: ["cone-labs", "acme-org"] })
    }
    if (path.includes("/graph")) {
      return Promise.resolve({
        id: page.id,
        title: page.title,
        detailed: false,
        job: page.job,
        working: page.working,
        paused: page.paused,
        stopped: page.stopped,
        lastSeq: 0,
        active: false,
        pre: [],
        lanes: [],
        post: [],
      })
    }
    return Promise.resolve(page)
  }) as never)
  render(
    <MemoryRouter initialEntries={["/c/r1"]}>
      <Routes>
        <Route path="/c/:id" element={<ConversationTab />} />
      </Routes>
    </MemoryRouter>,
  )
}

test("the composer takes the chat's width, level with the blocks above it, and the Observer reserves no room beside it", async () => {
  renderConversation(conversation)
  await act(async () => {})
  const send = await screen.findByRole("button", { name: "Send" })
  const footer = send.closest('[data-slot="chat-footer"]')
  const classes = footer?.className.split(" ") ?? []
  expect(classes).toContain("pl-0")
  expect(classes.filter((c) => /(^|:)pr-/.test(c))).toEqual(["pr-[calc(var(--chat-scrollbar,0px)+1rem)]"])
  expect(screen.queryByRole("navigation", { name: "Conversation journey" })).toBeNull()
})

test("the conversation names the choices still carried over, even when there are no open questions", async () => {
  renderConversation({
    ...conversation,
    mustHaves: [
      { key: "look", label: "How it looks", given: true, inherited: true, summary: "Warm paper tones" },
      { key: "users", label: "Users", given: true, summary: "Store staff only" },
    ],
  })
  const summary = await screen.findByText("Choices from the last build")
  expect(summary.closest("details")?.open).toBe(false)
  fireEvent.click(summary)
  expect(summary.closest("details")?.open).toBe(true)
  expect(screen.getByText("Warm paper tones")).toBeTruthy()
  expect(screen.queryByText("Store staff only")).toBeNull()
  expect(screen.getByText(/change any of these choices/i)).toBeTruthy()
})

test("an explicit text question accepts a written answer without stock choices", async () => {
  const question = "What note should be printed on the pickup receipt?"
  const followUp = "How should we show the collection time?"
  const post = vi.spyOn(api, "post").mockResolvedValue({} as never)
  renderConversation({
    ...conversation,
    questions: [
      { must_have: "open_point", kind: "text", text: question, recommended: "Bring your receipt" },
      { must_have: "open_point", kind: "single_choice", text: followUp, options: [{ label: "Print it", value: "On the receipt" }] },
    ],
  })
  await screen.findByRole("heading", { name: question })
  expect(screen.queryByRole("group", { name: "Choose one" })).toBeNull()
  expect(screen.queryByText(/pick ·/)).toBeNull()
  const answer = screen.getByLabelText("Your answer", { selector: "textarea[id=question-custom]" })
  fireEvent.change(answer, { target: { value: "Please use the side entrance." } })
  fireEvent.click(screen.getByRole("button", { name: "Next" }))
  fireEvent.click(screen.getByRole("button", { name: /Print it/ }))
  fireEvent.click(screen.getByRole("button", { name: "Send all 2 answers" }))
  await waitFor(() => expect(post).toHaveBeenCalledWith("/api/c/r1/answer", {
    text: `1. ${question}\nAnswer: Please use the side entrance.\n\n2. ${followUp}\nAnswer: On the receipt`,
  }))
})

test("without the run permission the chatbox is off with the reason, and the server's reason is shown as given", async () => {
  renderConversation({ ...conversation, access: { editor: true, acceptor: true, run: false, signOff: true, manage: false, role: "pm", reason: "Your role (PM) can't send to the factory. Ask an admin for Developer." } })
  await act(async () => {})
  expect(await screen.findByText("Your role (PM) can't send to the factory. Ask an admin for Developer.")).toBeTruthy()
  expect((screen.getByRole("textbox", { name: "Your answer" }) as HTMLInputElement).disabled).toBe(true)
  expect((screen.getByRole("button", { name: "Send" }) as HTMLButtonElement).disabled).toBe(true)
})

test("a role that can run keeps the chatbox on and shows no reason", async () => {
  renderConversation({ ...conversation, access: { editor: true, acceptor: true, run: true, signOff: true, manage: false, role: "developer" } })
  await act(async () => {})
  expect((await screen.findByRole("textbox", { name: "Your answer" }) as HTMLInputElement).disabled).toBe(false)
  expect(screen.queryByText(/can't send to the factory/)).toBeNull()
})

const queuedChat: ConversationPage = {
  ...conversation,
  messages: [
    { from: "person", text: "Add a basket", turn: 1, writer: "You", ts: 1000 },
    { from: "factory", text: "What should the basket hold?", turn: 1, writer: "The factory", ts: 1010 },
    { from: "person", text: "Books and bread", turn: 2, writer: "You", ts: 1020, delivery: "queued" },
    { from: "person", text: "Never mind", turn: 3, writer: "You", ts: 1030, delivery: "failed" },
  ],
}

test("a message the factory has not taken is marked queued, or not sent when it was refused", async () => {
  renderConversation(queuedChat)
  await act(async () => {})
  const marks = [...document.querySelectorAll('[data-mark="delivery"]')]
  expect(marks.map((m) => [m.getAttribute("data-delivery"), m.textContent])).toEqual([
    ["queued", "Queued"],
    ["failed", "Not sent"],
  ])
  expect(marks[1]?.className).toContain("text-destructive")
  expect(marks[0]?.className).not.toContain("text-destructive")
})

test("offline, a banner says chat still works, the words still send, and the factory's extras are off", async () => {
  const post = vi.spyOn(api, "post").mockResolvedValue({} as never)
  renderConversation({ ...queuedChat, offline: true })
  await act(async () => {})
  expect(screen.getByRole("status", { name: "" }).textContent).toContain("Chat still works")
  const add = screen.getByRole("button", { name: "Add attachment" }) as HTMLButtonElement
  expect(add.disabled || add.getAttribute("aria-disabled") === "true").toBe(true)
  const box = screen.getByRole("textbox", { name: "Your answer" }) as HTMLTextAreaElement
  expect(box.disabled).toBe(false)
  fireEvent.change(box, { target: { value: "Warm colours" } })
  fireEvent.click(screen.getByRole("button", { name: "Send" }))
  await waitFor(() => expect(post).toHaveBeenCalled())
  expect(post.mock.calls[0]?.[0]).toBe("/api/c/r1/answer")
})

test("offline keeps the role's disabled chatbox disabled", async () => {
  renderConversation({ ...queuedChat, offline: true, access: { ...queuedChat.access, run: false, reason: "Your role (PM) can't send to the factory." } })
  await act(async () => {})
  expect((screen.getByRole("textbox", { name: "Your answer" }) as HTMLTextAreaElement).disabled).toBe(true)
})

test("renders Decide for me only when canDecide is true and posts decide=1", async () => {
  const post = vi.spyOn(api, "post").mockResolvedValue({} as never)
  renderConversation({
    ...conversation,
    gate: { open: true, reason: "still needed from the person: pages" },
    canDecide: true,
    hasSuggestions: true,
  })
  await act(async () => {})
  const decide = await screen.findByRole("button", { name: "Decide for me" })
  expect(screen.queryByRole("button", { name: "Accept suggestions" })).toBeNull()
  await act(async () => {
    fireEvent.click(decide)
  })
  expect(post).toHaveBeenCalledWith("/api/c/r1/answer", { text: "", decide: "1" })
})

test("renders Accept suggestions when only suggested non-delegable must-haves remain and posts yes", async () => {
  const post = vi.spyOn(api, "post").mockResolvedValue({} as never)
  renderConversation({
    ...conversation,
    gate: { open: true, reason: "still needed from the person: users" },
    canDecide: false,
    hasSuggestions: true,
  })
  await act(async () => {})
  const accept = await screen.findByRole("button", { name: "Accept suggestions" })
  expect(screen.queryByRole("button", { name: "Decide for me" })).toBeNull()
  await act(async () => {
    fireEvent.click(accept)
  })
  expect(post).toHaveBeenCalledWith("/api/c/r1/answer", { text: "yes" })
})

test("hides Decide for me and shows a hint when human input is required without suggestions", async () => {
  renderConversation({
    ...conversation,
    gate: { open: true, reason: "still needed from the person: users" },
    canDecide: false,
    hasSuggestions: false,
  })
  await act(async () => {})
  await screen.findByRole("button", { name: "Send" })
  expect(screen.queryByRole("button", { name: "Decide for me" })).toBeNull()
  expect(screen.queryByRole("button", { name: "Accept suggestions" })).toBeNull()
  expect(screen.getByText(/only you can decide what remains/i)).toBeTruthy()
})

test("omits Decide for me, Accept suggestions, and the missing-input hint when the plan is ready", async () => {
  renderConversation({
    ...conversation,
    gate: { open: false, reason: "" },
    plain: "The plan is ready.",
    canDecide: false,
    hasSuggestions: false,
  })
  await act(async () => {})
  await screen.findByRole("button", { name: "Send" })
  expect(screen.queryByRole("button", { name: "Decide for me" })).toBeNull()
  expect(screen.queryByRole("button", { name: "Accept suggestions" })).toBeNull()
  expect(screen.queryByText(/only you can decide what remains/i)).toBeNull()
})

test("renders a clickable GitHub issue link in the request header and renders issue Markdown safely", async () => {
  const issueConv: ConversationPage = {
    ...conversation,
    source: {
      ref: "acme/shop#42",
      url: "https://github.com/acme/shop/issues/42",
      title: "Add wishlist",
      state: "closed",
      author: "alice",
    },
    messages: [
      {
        from: "person",
        turn: 1,
        writer: "You",
        ts: 1700000000,
        text: [
          "From GitHub issue [acme/shop#42](https://github.com/acme/shop/issues/42): Add wishlist",
          "",
          "| Field | Value |",
          "| --- | --- |",
          "| Item | Mug |",
          "",
          "- [x] Saved",
          "",
          "```ts",
          "const ok = true",
          "```",
          "",
          "<script>alert(1)</script>",
          "",
          "![shot](https://example.com/shot.png)",
        ].join("\n"),
      },
    ],
  }
  renderConversation(issueConv)
  await act(async () => {})
  const header = document.querySelector("header") as HTMLElement
  const headerLink = await within(header).findByRole("link", { name: /acme\/shop#42/i })
  expect(headerLink.getAttribute("href")).toBe("https://github.com/acme/shop/issues/42")
  expect(headerLink.textContent).toContain("closed")
  expect(screen.getByRole("table")).toBeTruthy()
  expect(screen.getByAltText("shot")).toBeTruthy()
  expect(document.querySelector("script")).toBeNull()
})

test("transcript renders attached image thumbnails with full-size preview modal and non-overflow styles", async () => {
  renderConversation({
    ...conversation,
    messages: [
      {
        from: "person",
        text: "",
        turn: 1,
        writer: "You",
        ts: 1700000000,
        images: [{ name: "wide-mockup.png", mimeType: "image/png", bytes: 4200, url: "/api/c/r1/images/0001-context-wide-mockup.png" }],
      },
      ...conversation.messages,
    ],
  })
  await act(async () => {})
  const thumb = await screen.findByAltText("wide-mockup.png")
  expect(thumb.getAttribute("src")).toBe("/api/c/r1/images/0001-context-wide-mockup.png")
  expect(thumb.className).toContain("max-w-full")
  expect(thumb.className).toContain("object-contain")

  fireEvent.click(screen.getByRole("button", { name: "View wide-mockup.png full size" }))
  expect(await screen.findByRole("dialog")).toBeTruthy()
})

test("composer supports paste, image-only send, text preservation on failure, and blocks paste while busy", async () => {
  const postSpy = vi.spyOn(api, "post").mockRejectedValueOnce(new Error("boom")).mockResolvedValueOnce({ ok: true } as never)
  renderConversation(conversation)
  await act(async () => {})

  const textarea = (await screen.findByPlaceholderText("Your answer")) as HTMLTextAreaElement
  const send = screen.getByRole("button", { name: "Send" }) as HTMLButtonElement
  expect(send.disabled).toBe(true)

  const clip = new File([new Uint8Array([9, 8])], "paste.png", { type: "image/png" })
  fireEvent.paste(textarea, {
    clipboardData: {
      items: [{ kind: "file", type: "image/png", getAsFile: () => clip }],
      files: [clip],
    },
  })
  expect(await screen.findByRole("button", { name: "Remove paste.png" })).toBeTruthy()
  expect(send.disabled).toBe(false)

  fireEvent.change(textarea, { target: { value: "Match these spacing tokens" } })
  fireEvent.click(send)
  await act(async () => {})
  expect(postSpy).toHaveBeenCalledTimes(1)
  expect(textarea.value).toBe("Match these spacing tokens")

  fireEvent.change(textarea, { target: { value: "" } })
  fireEvent.click(send)
  fireEvent.click(send)
  await act(async () => {})
  expect(postSpy).toHaveBeenCalledTimes(2)
  expect(postSpy.mock.calls[1]?.[1]).toBeInstanceOf(FormData)
})

test("pasting image while turn is busy does not attach", async () => {
  renderConversation({ ...conversation, busy: true, job: "ask" })
  await act(async () => {})
  const textarea = await screen.findByPlaceholderText(/The factory is working/i)
  const clip = new File([new Uint8Array([9, 8])], "late.png", { type: "image/png" })
  fireEvent.paste(textarea, {
    clipboardData: {
      items: [{ kind: "file", type: "image/png", getAsFile: () => clip }],
      files: [clip],
    },
  })
  expect(screen.queryByRole("button", { name: "Remove late.png" })).toBeNull()
})

test("allows editors to update and clear attached issues before confirmation, and hides editor once confirmed", async () => {
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  renderConversation({
    ...conversation,
    repository: { slug: "acme/shop", url: "https://github.com/acme/shop" },
    sources: [{ ref: "acme/shop#42", url: "https://github.com/acme/shop/issues/42", title: "Original issue" }],
    maxIssues: 5,
  })
  await act(async () => {})

  fireEvent.click(await screen.findByRole("button", { name: "Add attachment" }))
  fireEvent.click(await screen.findByRole("menuitem", { name: /Edit issues \(1\/5\)/ }))
  const issueInput = screen.getByLabelText("Attached GitHub issues")
  fireEvent.change(issueInput, { target: { value: "#43" } })
  fireEvent.click(screen.getByRole("button", { name: "Add issue" }))
  fireEvent.change(screen.getByLabelText(/Note for the Context creator/i), { target: { value: "Include checkout fix" } })

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Save issues" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/r1/issues", {
    issue: ["acme/shop#42", "acme/shop#43"],
    note: "Include checkout fix",
  })

  postSpy.mockClear()
  fireEvent.click(await screen.findByRole("button", { name: "Add attachment" }))
  fireEvent.click(await screen.findByRole("menuitem", { name: /Edit issues/ }))
  fireEvent.click(screen.getByRole("button", { name: "Remove acme/shop#42" }))
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Save issues" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/r1/issues", {})

  cleanup()
  renderConversation({
    ...conversation,
    confirmed: "alice@example.com",
    sources: [{ ref: "acme/shop#42" }],
  })
  await act(async () => {})
  expect(screen.queryByRole("button", { name: "Add attachment" })).toBeNull()
})

test("renders inline plan and posts autostart=1 when confirming and starting build", async () => {
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  renderConversation({
    ...conversation,
    plain: "## Summary\n\nBuild the basket page.",
    messages: [
      {
        from: "factory",
        text: "Everything is clear.\n\nThe plan is ready. Read it in plain words in /tmp/home/plain.md. If it is right, confirm it and we start.",
        turn: 1,
        writer: "The factory",
        ts: 0,
      },
    ],
  })
  await act(async () => {})

  expect(screen.queryByText(/\/tmp\/home\/plain\.md/)).toBeNull()
  expect(await screen.findByText("The plan in plain words")).toBeTruthy()
  expect(screen.getByText("Build the basket page.")).toBeTruthy()

  const btn = screen.getByRole("button", { name: "Confirm & start build" })
  await act(async () => {
    fireEvent.click(btn)
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/r1/confirm", { autostart: "1" })
})

test("renders confirmed workspace with inline build, preview, release controls, and collapsible plan", async () => {
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  renderConversation({
    ...conversation,
    confirmed: "alice@example.com",
    confirmedPlain: "## Summary\n\nConfirmed basket plan.",
    bound: true,
    now: "Everything you asked for is ready to try on the test site.",
    state: "Ready to try on the test site",
    lanes: [{ lane: "t1", title: "Basket UI", state: "Ready to try on the test site", reason: "", resumable: false, cells: [] }],
    release: { state: "green", standing: "ready", reasons: [] },
    releaseActions: { canSignOff: true, canHold: true, canRelease: false },
  })
  await act(async () => {})

  expect(await screen.findByRole("button", { name: "Continue build" })).toBeTruthy()
  expect(screen.getByRole("button", { name: /the test site/ })).toBeTruthy()
  expect(screen.getByRole("button", { name: "Sign off" })).toBeTruthy()
  expect(screen.getByText("1/1")).toBeTruthy()
  expect(screen.queryByText("Basket UI")).toBeNull()

  fireEvent.click(screen.getByRole("button", { name: /^Plan/ }))
  expect(await screen.findByText("Confirmed basket plan.")).toBeTruthy()

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Sign off" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/r1/signoff", {})
})

test("renders session visual snapshots and routes production release to project level", async () => {
  renderConversation({
    ...conversation,
    confirmed: "alice@example.com",
    bound: true,
    release: { state: "green", standing: "signed off", reasons: [] },
    releaseActions: { canSignOff: false, canHold: true, canRelease: true },
    pairs: [
      {
        what: "Home screen at 1280x720",
        before: "before.png",
        after: "after.png",
        predicted: true,
        screen: "Home screen",
        width: 1280,
        height: 720,
      },
    ],
  })
  await act(async () => {})

  expect(await screen.findByText("1 changed")).toBeTruthy()
  expect(screen.getByRole("button", { name: "Compare before and after: Home screen at 1,280 × 720" })).toBeTruthy()
  expect(screen.getByRole("link", { name: "Manage release on shop" }).getAttribute("href")).toBe("/p/shop#project-release")
  expect(screen.getByRole("link", { name: "Open Screens" }).getAttribute("href")).toBe("/c/r1/signoff")
})

test("renders live step activity lines while setup or devops is running and actionable error guidance on failure", async () => {
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  renderConversation({
    ...conversation,
    busy: true,
    activity: {
      action: "confirm",
      label: "Setting up project & running checks",
      detail: "running unit (npm test)",
      startedAt: Math.floor(Date.now() / 1000) - 10,
      lines: ["setup: checking project repository...", "project-gate: running unit (npm test)..."],
    },
  })
  await act(async () => {})

  expect(await screen.findByText("Setting up project & running checks")).toBeTruthy()
  expect(screen.queryByText("project-gate: running unit (npm test)...")).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: "Show details" }))
  expect(screen.getByText("project-gate: running unit (npm test)...")).toBeTruthy()

  cleanup()
  renderConversation({
    ...conversation,
    plain: "Ready plan",
    failed: "project gate did not pass (unit): unit exited 1",
  })
  await act(async () => {})

  expect(await screen.findByText("Project setup or base checks failed.")).toBeTruthy()
  expect(screen.getByRole("alert").closest(".bg-card")?.querySelector(".kerb-danger")).toBeTruthy()
  expect(screen.getByText("What happened")).toBeTruthy()
  expect(screen.getByText("Why it happened")).toBeTruthy()
  expect(screen.getByText("What you can do right now")).toBeTruthy()
  expect(screen.getByText("Technical details")).toBeTruthy()

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Retry confirm & setup" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/r1/confirm", { autostart: "1" })
})

test("posts one repository name when the form submits twice before the response", async () => {
  const response = Promise.withResolvers<{ ok: boolean }>()
  const post = vi.spyOn(api, "post").mockReturnValueOnce(response.promise)
  renderConversation({ ...conversation, project: "", suggestedRepoName: "bakery-orders" })

  const button = await screen.findByRole("button", { name: "Confirm repo name" })
  const form = button.closest("form")
  if (!form) throw new Error("Missing repository name form")
  act(() => {
    fireEvent.submit(form)
    fireEvent.submit(form)
  })

  expect(post).toHaveBeenCalledTimes(1)
  expect(button.hasAttribute("disabled")).toBe(true)
  expect(button.getAttribute("aria-busy")).toBe("true")
  await act(async () => response.resolve({ ok: true }))
})

test("renders local draft repo confirmation, one-by-one interactive question widget, and the Mock UI card with its viewer and comment pins", async () => {
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  renderConversation({
    ...conversation,
    project: "",
    suggestedRepoName: "bakery-orders",
    repoConfirmed: false,
    githubOwner: "huyhuyhuy8s",
    needsName: true,
    mustHaves: [
      { key: "goal", label: "Goal", given: true, summary: "Bakery orders" },
      { key: "users", label: "Users", given: false },
    ],
    questions: [
      {
        must_have: "users",
        text: "Who will use the ordering site?",
        kind: "single_choice",
        recommended: "Local customers & bakery staff",
        options: [
          { label: "Customers & bakery staff", value: "Local customers place orders and bakery staff manage fulfillment", recommended: true },
          { label: "Wholesale buyers only", value: "Registered bakery wholesale clients" },
        ],
      },
    ],
  })

  expect(await screen.findByText("Local draft project")).toBeTruthy()
  const repoInput = screen.getByLabelText(/Suggested GitHub repository name/) as HTMLInputElement
  expect(repoInput.value).toBe("bakery-orders")
  const owner = screen.getByLabelText("GitHub owner") as HTMLSelectElement
  expect(owner.value).toBe("huyhuyhuy8s")
  expect(await screen.findByRole("option", { name: "acme-org" })).toBeTruthy()
  expect(within(owner).getAllByRole("option").map((o) => o.textContent)).toEqual(["huyhuyhuy8s", "cone-labs", "acme-org"])
  expect(screen.getByText("huyhuyhuy8s/bakery-orders")).toBeTruthy()
  fireEvent.change(repoInput, { target: { value: "fresh-bakery" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Confirm repo name" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/r1/repo-name", { name: "fresh-bakery", owner: "huyhuyhuy8s" })
  postSpy.mockClear()
  fireEvent.change(owner, { target: { value: "acme-org" } })
  expect(screen.getByText("acme-org/fresh-bakery")).toBeTruthy()
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Confirm repo name" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/r1/repo-name", { name: "fresh-bakery", owner: "acme-org" })

  expect(screen.getByText("Who will use the ordering site?")).toBeTruthy()
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: /Customers & bakery staff/ }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/r1/answer", {
    text: "1. Who will use the ordering site?\nAnswer: Local customers place orders and bakery staff manage fulfillment",
  })

  cleanup()
  postSpy.mockClear()
  renderConversation({
    ...conversation,
    plain: "Build fresh-bakery with Home and Cart.",
    mockUI: {
      title: "Midnight 2027",
      summary: "New Year countdown",
      projectType: "web-app",
      template: "countdown",
      brand: "Midnight 2027",
      rev: 1,
      designed: true,
      palette: ["#12062b", "#7c3aed", "#ec4899", "#fbbf24"],
      screens: [{ id: "home", name: "Countdown", description: "Welcome 2027" }],
      comments: [],
      pending: 0,
      approved: false,
    },
  })

  expect(await screen.findByText(/Mock UI: Midnight 2027/)).toBeTruthy()
  expect(screen.getByText("Event countdown")).toBeTruthy()
  expect(screen.queryByRole("button", { name: "Confirm & start build" })).toBeNull()
  expect(screen.queryByRole("dialog", { name: "Mock UI viewer" })).toBeNull()

  fireEvent.click(screen.getByRole("button", { name: "Open mock viewer" }))
  const dialog = await screen.findByRole("dialog", { name: "Mock UI viewer" })
  const frame = within(dialog).getByTitle(/Countdown \(desktop\)/) as HTMLIFrameElement
  expect(frame.getAttribute("sandbox")).toBe("allow-scripts")
  expect(frame.getAttribute("src")).toBe("/api/c/r1/mock-ui/frame?screen=home&device=desktop&rev=1")

  fireEvent.click(within(dialog).getByRole("button", { name: "Mobile" }))
  expect(within(dialog).getByTitle(/Countdown \(mobile\)/).getAttribute("src")).toContain("device=mobile")

  fireEvent.click(within(dialog).getByRole("button", { name: /Comment mode/ }))
  const pinned = within(dialog).getByTitle(/Countdown \(mobile\)/) as HTMLIFrameElement
  await act(async () => {
    window.dispatchEvent(
      new MessageEvent("message", {
        source: pinned.contentWindow,
        data: { t12: 1, type: "pin", selector: "body > main:nth-of-type(1) > h1:nth-of-type(1)", label: "Welcome 2027", x: 0.5, y: 0.25, pageX: 0.4, pageY: 0.1, viewW: 390, viewH: 1200 },
      }),
    )
  })
  fireEvent.change(within(dialog).getByLabelText("Comment"), { target: { value: "Make the title gold" } })
  await act(async () => {
    fireEvent.click(within(dialog).getByRole("button", { name: "Add comment" }))
  })
  expect(postSpy).toHaveBeenCalledWith(
    "/api/c/r1/mock-ui/comments",
    expect.objectContaining({ screen: "home", device: "mobile", selector: "body > main:nth-of-type(1) > h1:nth-of-type(1)", note: "Make the title gold", view_w: "390" }),
  )

  await act(async () => {
    fireEvent.click(within(dialog).getByRole("button", { name: "Approve Mock UI" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/r1/mock-ui/approve", expect.objectContaining({ tokens: expect.any(String) }))
})

test("a factory reply shows when it came and how long it took, and leaves out what is unknown", async () => {
  renderConversation({
    ...conversation,
    messages: [
      { from: "person", writer: "Lan", turn: 1, ts: 1700000000, text: "Build a bakery shop" },
      { from: "factory", writer: "The factory", turn: 1, ts: 1700000072, took: 72, text: "First reply" },
      { from: "person", writer: "Lan", turn: 2, ts: 1700000100, text: "More please" },
      { from: "factory", writer: "The factory", turn: 2, ts: 1700000150, text: "Second reply" },
      { from: "person", writer: "Lan", turn: 3, ts: 1700000200, text: "And again" },
      { from: "factory", writer: "The factory", turn: 3, ts: 0, text: "Third reply" },
    ],
  })

  await screen.findByText("First reply")
  const [first, second, third] = screen.getAllByText(/^The factory/)
  expect(first?.textContent).toMatch(/^The factory · .+ · took 1m 12s$/)
  const firstTime = first?.querySelector("time")
  expect(firstTime?.hasAttribute("title")).toBe(false)
  fireEvent.mouseEnter(firstTime!)
  fireEvent.mouseMove(firstTime!)
  await waitFor(() => expect(document.querySelector("[data-slot=tooltip-content]")?.textContent).toMatch(/2023/))
  expect(second?.textContent).not.toContain("took")
  expect(second?.querySelector("time")).not.toBeNull()
  expect(third?.textContent).toBe("The factory")
})

test("strips duplicate question wall from factory bubble and supports pick best default", async () => {
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  renderConversation({
    ...conversation,
    messages: [
      { from: "person", writer: "Lan", turn: 1, ts: 1700000000, text: "Build a bakery shop" },
      {
        from: "factory",
        writer: "The factory",
        turn: 1,
        ts: 1700000010,
        text: "Got it, a bakery shop!\n\nTo start, I still need:\n1. What is the main journey?",
      },
    ],
    mustHaves: [
      { key: "goal", label: "Goal", given: true, summary: "Bakery shop" },
      { key: "core_journey", label: "Core journey", given: false },
    ],
    questions: [
      {
        must_have: "core_journey",
        text: "What is the main journey a shopper completes?",
        kind: "single_choice",
        recommended: "Browse and order bread",
        options: [
          { label: "Browse & order", value: "Browse and order bread", recommended: true },
          { label: "Reserve pickup slot", value: "Book a morning pickup slot" },
        ],
      },
    ],
  })

  expect(await screen.findByText("Got it, a bakery shop!")).toBeTruthy()
  expect(screen.queryByText(/To start, I still need:/)).toBeNull()
  expect(screen.getAllByText("Core journey").length).toBeGreaterThan(0)
  expect(screen.queryByText("core_journey")).toBeNull()

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Not sure — pick best default" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/r1/answer", {
    text: "1. What is the main journey a shopper completes?\nAnswer: Browse and order bread",
  })
})

test("renders the early mock card while questions are open and manages comments from its viewer", async () => {
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  renderConversation({
    ...conversation,
    questions: [
      {
        must_have: "look",
        text: "Which look fits best?",
        kind: "style_palette",
        recommended: "Warm cream & espresso",
      },
    ],
    mockUI: {
      title: "Fresh Bakery",
      summary: "Daily bread and pastries",
      projectType: "web-app",
      template: "ecommerce",
      rev: 2,
      designed: true,
      palette: ["#fff7ed", "#c2410c", "#f59e0b", "#7c2d12"],
      screens: [
        { id: "home", name: "Home", capability: "storefront" },
        { id: "menu", name: "Menu", description: "Full bread catalogue" },
      ],
      comments: [
        { id: "mc-1", n: 1, screen: "menu", device: "tablet", selector: "body > main:nth-of-type(1)", x: 0.1, y: 0.2, pageX: 0.1, pageY: 0.2, viewW: 820, viewH: 1100, note: "Show prices", by: "rosa@example.com", at: 1764400000 },
        { id: "mc-2", n: 2, screen: "home", device: "desktop", selector: "body > main:nth-of-type(1)", x: 0.1, y: 0.2, pageX: 0.1, pageY: 0.2, viewW: 1280, viewH: 900, note: "Bigger logo", by: "rosa@example.com", at: 1764400100, submitted: true, addressed: 2 },
      ],
      pending: 0,
      approved: false,
    },
  })

  expect(await screen.findByText(/Early mock: Fresh Bakery/)).toBeTruthy()
  expect(screen.getByText("Shop")).toBeTruthy()
  expect(screen.getByText(/2 comments · 1 to send/)).toBeTruthy()
  expect(screen.queryByRole("button", { name: "Approve" })).toBeNull()

  fireEvent.click(screen.getByRole("button", { name: "Open mock viewer" }))
  const dialog = await screen.findByRole("dialog", { name: "Mock UI viewer" })
  expect(within(dialog).getByText("Show prices")).toBeTruthy()
  expect(within(dialog).getByText("Redrawn in turn 2")).toBeTruthy()
  expect(within(dialog).queryByRole("button", { name: "Approve Mock UI" })).toBeNull()

  fireEvent.click(within(dialog).getByRole("button", { name: "Show comment 1" }))
  expect(within(dialog).getByTitle(/Menu \(tablet\)/)).toBeTruthy()

  await act(async () => {
    fireEvent.click(within(dialog).getByRole("button", { name: /Send 1 to factory/ }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/r1/mock-ui/comments/send", {})
  await act(async () => {
    fireEvent.click(within(dialog).getByRole("button", { name: "Delete comment 2" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/r1/mock-ui/comments/mc-2/delete", {})

  fireEvent.keyDown(dialog, { key: "Escape" })
  expect(screen.queryByRole("dialog", { name: "Mock UI viewer" })).toBeNull()
})

const sixQuestions: NonNullable<ConversationPage["questions"]> = ["goal", "users", "pages", "core_journey", "look", "out_of_scope"].map((key, i) => ({
  id: `q1-${i + 1}`,
  must_have: key,
  text: `Question number ${i + 1}?`,
  kind: "single_choice" as const,
  options: [
    { label: `First ${i + 1}`, value: `first-${i + 1}` },
    { label: `Second ${i + 1}`, value: `second-${i + 1}` },
    { label: `Third ${i + 1}`, value: `third-${i + 1}` },
  ],
}))

test("a batch of six questions is a 1 / 6 stepper with back and forward, keyboard picks, and one batch submit", async () => {
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  renderConversation({ ...conversation, questions: sixQuestions })
  await act(async () => {})

  expect(await screen.findByText("(1 / 6)")).toBeTruthy()
  expect(screen.getByText("Q1")).toBeTruthy()
  expect(screen.getByRole("heading", { name: "Question number 1?" })).toBeTruthy()
  expect((screen.getByRole("button", { name: "Next" }) as HTMLButtonElement).disabled).toBe(true)

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: /Second 1/ }))
  })
  expect(screen.getByText("(2 / 6)")).toBeTruthy()

  await act(async () => {
    fireEvent.keyDown(document, { key: "3" })
  })
  expect(screen.getByText("(3 / 6)")).toBeTruthy()

  await act(async () => {
    fireEvent.keyDown(document, { key: "ArrowLeft" })
  })
  expect(screen.getByText("(2 / 6)")).toBeTruthy()
  expect(screen.getByRole("button", { name: /Third 2/ }).getAttribute("aria-pressed")).toBe("true")
  await act(async () => {
    fireEvent.keyDown(document, { key: "ArrowRight" })
  })
  expect(screen.getByText("(3 / 6)")).toBeTruthy()

  for (const n of [1, 2, 3]) {
    await act(async () => {
      fireEvent.keyDown(document, { key: String(n) })
    })
  }
  expect(screen.getByText("(6 / 6)")).toBeTruthy()
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: /Third 6/ }))
  })
  expect(screen.getByText("Review your answers")).toBeTruthy()
  expect(postSpy).not.toHaveBeenCalled()
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Send all 6 answers" }))
  })
  const sent = postSpy.mock.calls[0]?.[1] as { text: string }
  expect(postSpy.mock.calls[0]?.[0]).toBe("/api/c/r1/answer")
  expect(sent.text.startsWith("1. Question number 1?\nAnswer: second-1\n\n2. Question number 2?\nAnswer: third-2\n\n3. Question number 3?\nAnswer: first-3")).toBe(true)
  expect(sent.text).toContain("6. Question number 6?\nAnswer: third-6")
})

test("a custom answer replaces the picked option and moves on", async () => {
  vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  renderConversation({ ...conversation, questions: sixQuestions })
  await act(async () => {})
  const field = await screen.findByLabelText("Or write your own answer")
  fireEvent.change(field, { target: { value: "Neighbours on my street" } })
  await act(async () => {
    fireEvent.keyDown(field, { key: "Enter" })
  })
  expect(screen.getByText("(2 / 6)")).toBeTruthy()
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Go to question 1 (answered)" }))
  })
  expect((screen.getByLabelText("Or write your own answer") as HTMLTextAreaElement).value).toBe("Neighbours on my street")
})

test("answered questions fold to one line that opens to each question with its answer", async () => {
  renderConversation({
    ...conversation,
    messages: [
      { from: "person", writer: "You", turn: 1, ts: 1700000000, text: "Build a bakery shop" },
      {
        from: "factory",
        writer: "The factory",
        turn: 1,
        ts: 0,
        text: "Got it.\n\nTo start, I still need:\n1. Who uses it?\n2. Which pages?",
        questions: [
          { id: "q1-1", must_have: "users", text: "Who uses it?", options: [{ label: "Neighbours" }, { label: "Tourists" }] },
          { id: "q1-2", must_have: "pages", text: "Which pages?", options: [{ label: "Home" }, { label: "Menu" }] },
        ],
      },
      {
        from: "person",
        writer: "You",
        turn: 2,
        ts: 1700000100,
        text: "1. Who uses it?\nAnswer: Tourists\n\n2. Which pages?\nAnswer: Only a calendar page",
        answers: [
          { id: "q1-1", must_have: "users", question: "Who uses it?", answer: "Tourists" },
          { id: "q1-2", must_have: "pages", question: "Which pages?", answer: "Only a calendar page" },
        ],
      },
      { from: "factory", writer: "The factory", turn: 2, ts: 0, text: "Thanks, noted." },
    ],
  })
  await act(async () => {})
  const block = (await screen.findByRole("region", { name: "Questions and answers" })) as HTMLElement
  const summary = within(block).getByRole("button", { name: /2 questions answered/ })
  expect(summary.textContent).toContain("You")
  expect(within(block).queryByText("Only a calendar page")).toBeNull()
  await act(async () => {
    fireEvent.click(summary)
  })
  const answers = within(block).getByRole("list", { name: "Answers" })
  expect(within(answers).getByText("Who uses it?")).toBeTruthy()
  expect(within(answers).getByText("Tourists")).toBeTruthy()
  expect(within(answers).getByText("Only a calendar page")).toBeTruthy()
  expect(within(block).queryByText(/Not chosen/)).toBeNull()
  expect(screen.queryByText(/To start, I still need/)).toBeNull()
  expect(screen.queryByText(/Answer: Tourists/)).toBeNull()
})

test("the plan reads as a summary, a scope table, a step timeline, risks and assumptions, and an acceptance list", async () => {
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  renderConversation({
    ...conversation,
    plain: "## Summary\n\nBuild the basket page.",
    plan: {
      title: "Basket page",
      summary: "Shoppers add bread to a basket and see the total.",
      scope: [
        { in: true, name: "Basket", detail: "As a shopper, I want a basket." },
        { in: false, name: "Online payments", detail: "" },
      ],
      steps: [
        { title: "Confirm the plan", detail: "You confirm.", owner: "You", role: "Acceptor" },
        { title: "Build Basket", detail: "Written and tested.", owner: "The factory", role: "Engineer" },
      ],
      risks: ["Basket cannot start until Layout has landed."],
      assumptions: [{ question: "Which font?", choice: "Inter", reason: "Readable.", changeable: true }],
      acceptance: [{ name: "Basket", items: [{ id: "B-REQ-1", text: "The basket will total prices.", priority: "must", scenarios: ["Two loaves"] }] }],
    },
  })
  await act(async () => {})
  expect(await screen.findByText("Shoppers add bread to a basket and see the total.")).toBeTruthy()
  const table = screen.getByRole("table")
  expect(within(table).getByText("Online payments")).toBeTruthy()
  const timeline = screen.getByRole("list", { name: "Timeline" })
  expect(within(timeline).getByText("Engineer")).toBeTruthy()
  expect(screen.getByText("Basket cannot start until Layout has landed.")).toBeTruthy()
  expect(screen.getByText("Inter")).toBeTruthy()
  expect(screen.getByText("The basket will total prices.")).toBeTruthy()

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Request a change" }))
  })
  fireEvent.change(screen.getByLabelText("What should change in the plan?"), { target: { value: "Add a wishlist" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Send change request" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/r1/answer", { text: "Change the plan: Add a wishlist" })
})

const stuckLane = { lane: "t1", title: "Shared layout", state: "Stuck: needs you", reason: "- [blocking] question for a person: Which port?", resumable: true, cells: [] }

const laneQuestion: QuestionEntry = {
  id: "e7",
  asker: "engineer",
  lane: "t1",
  text: "Which port should the dev server use?",
  options: [
    { label: "3000", description: "The usual one" },
    { label: "8080", recommended: true },
  ],
  status: "open",
  answer: "",
}

test("after the plan is confirmed the messages come first and the status and next action follow them", async () => {
  renderConversation({
    ...conversation,
    confirmed: "alice@example.com",
    confirmedPlain: "## Summary\n\nPlan.",
    bound: true,
    messages: [
      { from: "person", text: "Build me a basket", turn: 1, writer: "alice", ts: 0 },
      { from: "factory", text: "What should the basket hold?", turn: 2, writer: "", ts: 0 },
    ],
  })
  await act(async () => {})

  const transcript = await screen.findByRole("heading", { name: "Transcript" })
  const status = screen.getByRole("heading", { name: "Status" })
  expect(transcript.compareDocumentPosition(status) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
})

test.each([
  { name: "viewer", access: { ...conversation.access, run: false }, waitPaused: false, guidance: /can't try again/ },
  { name: "paused", access: conversation.access, waitPaused: true, guidance: /resume the conversation before trying again/i },
])("a $name can inspect a stopped part without retry access", async ({ access, waitPaused, guidance }) => {
  renderConversation({ ...conversation, confirmed: "alice@example.com", bound: true, lanes: [stuckLane], access, waitPaused })
  const frame = await screen.findByRole("region", { name: waitPaused ? "Paused" : "We need you" })
  expect(within(frame).getByText(guidance)).toBeTruthy()
  expect(within(frame).queryByRole("button", { name: "Try again" })).toBeNull()
  expect(within(frame).getByRole("button", { name: "Ask why" })).toBeTruthy()
  fireEvent.click(within(frame).getByText("Technical details"))
  expect(within(frame).getByText("question for a person: Which port?")).toBeTruthy()
})

test.each([false, true])("a plan (detailed=%s) links to blocker details without dumping the log", (detailed) => {
  const reason = "The pickup route accepts requests without a limit"
  render(
    <MemoryRouter>
      <PlanView conversation="r1" detailed={detailed} plan={{ confirmed: true, lanes: [{ ...stuckLane, reason: `- [blocking] ${reason}\n- [blocking] Additional per-viewport output` }], text: "## What you asked for\n\nA pickup form.", understood: [] }} />
    </MemoryRouter>,
  )
  expect(within(screen.getByRole("region", { name: "Summary" })).getByText("Confirmed")).toBeTruthy()
  const parts = screen.getByRole("region", { name: "Parts" })
  expect(within(parts).getByText(reason)).toBeTruthy()
  expect(parts.textContent).not.toMatch(/\[blocking\]|per-viewport output/)
  expect(within(parts).getByRole("link", { name: "See why" }).getAttribute("href")).toBe("/c/r1/evidence/factory?view=detailed#part-t1")
  const text = screen.getByRole("region", { name: "The plan in plain words" })
  const summary = within(text).getByText("Read the whole plan")
  const disclosure = summary.closest("details")
  expect(disclosure?.open).toBe(false)
  fireEvent.click(summary)
  expect(disclosure?.open).toBe(true)
  expect(within(text).getByRole("heading", { name: "What you asked for" })).toBeTruthy()
})

test("a draft with no parts or written plan can still be reviewed", () => {
  render(
    <MemoryRouter>
      <PlanView conversation="r1" detailed={false} plan={{ confirmed: false, lanes: [], text: null, understood: [] }} />
    </MemoryRouter>,
  )
  expect(within(screen.getByRole("region", { name: "Summary" })).getByRole("link", { name: "Review and confirm" }).getAttribute("href")).toBe("/c/r1")
  expect(screen.getByText("There is no written plan.")).toBeTruthy()
  expect(screen.queryByRole("region", { name: "Parts" })).toBeNull()
})

test("a part's open question is the one next step: the question, its options and an answer box, without a stale setup error or red release", async () => {
  const post = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  renderConversation(
    {
      ...conversation,
      confirmed: "alice@example.com",
      bound: true,
      failed: "exit status 2",
      now: "Shared layout is stuck and needs you.",
      state: "Blocked",
      lanes: [stuckLane],
      release: { state: "red", standing: "", reasons: ["the release checks have not run"] },
    },
    [laneQuestion],
  )
  await act(async () => {})

  expect(await screen.findByText("Which port should the dev server use?")).toBeTruthy()
  expect(screen.getByRole("button", { name: /8080/ })).toBeTruthy()
  expect(screen.queryByText("Setup and confirmation could not finish")).toBeNull()
  expect(screen.queryByText("exit status 2")).toBeNull()
  expect(screen.queryByText("Shared layout is stuck and needs you.")).toBeNull()
  expect(screen.queryByRole("button", { name: "Try again" })).toBeNull()
  expect(screen.queryByRole("button", { name: "Continue build" })).toBeNull()
  expect(screen.queryByText("Not ready to release")).toBeNull()
  expect(screen.getByText("Not yet")).toBeTruthy()

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: /8080/ }))
  })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: /Send answer/ }))
  })
  expect(post).toHaveBeenCalledWith("/api/c/r1/build", { text: "8080", lane: "t1" })
})

test("an own-words answer replaces the picked option for a part's question", async () => {
  const post = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  renderConversation({ ...conversation, confirmed: "alice@example.com", bound: true, lanes: [stuckLane] }, [laneQuestion])
  await act(async () => {})

  await act(async () => {
    fireEvent.click(await screen.findByRole("button", { name: /3000/ }))
  })
  fireEvent.change(screen.getByLabelText("Or answer in your own words"), { target: { value: "Use 5173" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: /Send answer/ }))
  })
  expect(post).toHaveBeenCalledWith("/api/c/r1/build", { text: "Use 5173", lane: "t1" })
})

test("answering a question when two lanes have open questions routes the reply to that specific lane", async () => {
  const post = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  const secondLane = { ...stuckLane, lane: "t2", title: "Checkout API" }
  const secondQuestion: QuestionEntry = {
    id: "e8",
    asker: "engineer",
    lane: "t2",
    text: "Which currency should be default?",
    options: [{ label: "USD" }, { label: "EUR" }],
    status: "open",
    answer: "",
  }
  renderConversation({ ...conversation, confirmed: "alice@example.com", bound: true, lanes: [stuckLane, secondLane] }, [laneQuestion, secondQuestion])
  await act(async () => {})

  await act(async () => {
    fireEvent.click(await screen.findByRole("button", { name: /8080/ }))
  })
  const sendButtons = screen.getAllByRole("button", { name: /Send answer/ })
  await act(async () => {
    fireEvent.click(sendButtons[0]!)
  })
  expect(post).toHaveBeenCalledWith("/api/c/r1/build", { text: "8080", lane: "t1" })
})

test("once parts exist, a failed run is the build that stopped, never a setup error that finished long ago", async () => {
  renderConversation({
    ...conversation,
    confirmed: "alice@example.com",
    bound: true,
    failed: "exit status 2",
    lanes: [{ ...stuckLane, state: "Being built", reason: "" }],
  })
  await act(async () => {})

  expect(await screen.findByText("The build stopped with an error.")).toBeTruthy()
  expect(screen.queryByText("Setup and confirmation could not finish.")).toBeNull()
  expect(screen.getByText("The factory stopped unexpectedly before finishing this step.")).toBeTruthy()
})

test("FailedBanner surfaces collapsed Ask why chat that posts to /api/c/{id}/explain and renders the explanation", async () => {
  const post = vi.spyOn(api, "post").mockResolvedValue({ answer: "GitHub rejected the push because the token expired." } as never)
  renderConversation({
    ...conversation,
    failed: "exit status 1",
  })
  await act(async () => {})

  const trigger = await screen.findByRole("button", { name: "Ask why" })
  expect(trigger.getAttribute("aria-expanded")).toBe("false")
  fireEvent.click(trigger)
  expect(trigger.getAttribute("aria-expanded")).toBe("true")

  const starter = screen.getByRole("button", { name: "Why did this fail?" })
  await act(async () => {
    fireEvent.click(starter)
  })
  expect(post).toHaveBeenCalledWith("/api/c/r1/explain", {
    lane: "",
    question: "Why did this fail?",
    history: "[]",
  })
  expect(await screen.findByText("GitHub rejected the push because the token expired.")).toBeTruthy()
})

test("retry after a failed edit on a drafted plan retries the answer via /resume and never calls /confirm", async () => {
  const post = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  renderConversation({
    ...conversation,
    plain: "## Summary\n\nBuild the basket page.",
    pending: true,
    failed: "exit status 1",
    access: { editor: true, acceptor: true, run: true, signOff: true, manage: true },
  })
  await act(async () => {})

  expect(await screen.findByText("Your message could not be processed.")).toBeTruthy()
  expect(screen.queryByText("Setup and confirmation could not finish.")).toBeNull()

  const retryBtn = screen.getByRole("button", { name: "Retry answer" })
  expect(screen.queryByRole("button", { name: "Retry confirm & setup" })).toBeNull()
  await act(async () => {
    fireEvent.click(retryBtn)
  })
  expect(post).toHaveBeenCalledWith("/api/c/r1/resume", {})
  expect(post).not.toHaveBeenCalledWith("/api/c/r1/confirm", expect.anything())
})

test("retry when confirm itself fails (no pending edit) shows confirm context and posts to /confirm", async () => {
  const post = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  renderConversation({
    ...conversation,
    plain: "## Summary\n\nBuild the basket page.",
    pending: false,
    failed: "exit status 1",
    access: { editor: true, acceptor: true, run: true, signOff: true, manage: true },
  })
  await act(async () => {})

  expect(await screen.findByText("Setup and confirmation could not finish.")).toBeTruthy()
  const retryBtn = screen.getByRole("button", { name: "Retry confirm & setup" })
  await act(async () => {
    fireEvent.click(retryBtn)
  })
  expect(post).toHaveBeenCalledWith("/api/c/r1/confirm", { autostart: "1" })
})

test("non-acceptor editor whose edit fails after a plan exists still gets Retry answer (/resume)", async () => {
  const post = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  renderConversation({
    ...conversation,
    plain: "## Summary\n\nBuild the basket page.",
    pending: true,
    failed: "exit status 1",
    access: { editor: true, acceptor: false, run: true, signOff: false, manage: false },
  })
  await act(async () => {})

  expect(await screen.findByText("Your message could not be processed.")).toBeTruthy()
  const retryBtn = screen.getByRole("button", { name: "Retry answer" })
  await act(async () => {
    fireEvent.click(retryBtn)
  })
  expect(post).toHaveBeenCalledWith("/api/c/r1/resume", {})
})

test("non-editor acceptor with a failed pending edit is never offered Retry confirm & setup", async () => {
  renderConversation({
    ...conversation,
    plain: "## Summary\n\nBuild the basket page.",
    pending: true,
    failed: "exit status 1",
    access: { editor: false, acceptor: true, run: true, signOff: true, manage: true },
  })
  await act(async () => {})

  expect(await screen.findByText("Your message could not be processed.")).toBeTruthy()
  expect(screen.queryByRole("button", { name: "Retry confirm & setup" })).toBeNull()
  expect(screen.queryByRole("button", { name: "Retry answer" })).toBeNull()
})

test("editor without run access is never offered Retry answer or Retry confirm & setup when a pending edit fails", async () => {
  renderConversation({
    ...conversation,
    plain: "## Summary\n\nBuild the basket page.",
    pending: true,
    failed: "exit status 1",
    access: { editor: true, acceptor: true, run: false, signOff: true, manage: true },
  })
  await act(async () => {})

  expect(await screen.findByText("Your message could not be processed.")).toBeTruthy()
  expect(screen.queryByRole("button", { name: "Retry answer" })).toBeNull()
  expect(screen.queryByRole("button", { name: "Retry confirm & setup" })).toBeNull()
})

test("an unconfirmed editor conversation marks its frame as a fill page so the composer sits at the bottom of #main", async () => {
  renderConversation({
    ...conversation,
    confirmed: "",
    access: { editor: true, acceptor: true, run: true, signOff: true, manage: true },
  })
  await act(async () => {})

  expect(document.querySelector("[data-fill-page]")).toBeTruthy()
})

test("a confirmed conversation does not mark its frame as a fill page", async () => {
  renderConversation({
    ...conversation,
    confirmed: "alice@example.com",
    bound: true,
    access: { editor: true, acceptor: true, run: true, signOff: true, manage: true },
  })
  await act(async () => {})

  expect(document.querySelector("[data-fill-page]")).toBeNull()
})

test("conversation columns drop the left gutter on mid-size desktop containers so the thread stays wide on laptop screens", async () => {
  renderConversation(conversation)
  await act(async () => {})

  const aside = screen.getByRole("complementary", { name: "Observer and Ask why" })
  const grid = aside.parentElement
  expect(grid?.className).toContain("@4xl:grid-cols-[0px_calc(100%-11rem)_11rem]")
  expect(grid?.className).toContain("@7xl:grid-cols-[11rem_calc(100%-22rem)_11rem]")
})
