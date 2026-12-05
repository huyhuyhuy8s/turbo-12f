import { CaretRight, CheckCircle, MagicWand } from "@phosphor-icons/react"
import { useReducedMotion } from "motion/react"
import { useEffect, useLayoutEffect, useRef, useState, type FormEvent } from "react"

import type { Form } from "@/api/client"
import { useLive } from "@/api/live"
import type { ContextQuestion, ConversationPage } from "@/api/types"
import { type Agent } from "@/components/agent-tile"
import { FailedBanner } from "@/components/banners"
import { BrandMark } from "@/components/brand"
import { ConversationColumns } from "@/components/conversation/columns"
import { DeliveryMark, OfflineBanner } from "@/components/conversation/delivery"
import { ReplyStamp } from "@/components/conversation/reply-stamp"
import { useChatScrollbar } from "@/components/conversation/scroll-gutter"
import { failedPhaseOf, retryFailed } from "@/components/overview/actions/use-retry-failed"
import { Plan } from "@/components/overview/actions/plan-card"
import { WorkControls } from "@/components/overview/actions/work-controls"
import { ConfirmedPlanCard, DeliveryWorkspace, LiveActivityCard } from "@/components/conversation-workspace"
import { InteractiveQuestionCard } from "@/components/interactive-question-card"
import { Markdown } from "@/components/markdown"
import { MockUIStudio } from "@/components/mock-ui-studio"
import { NeedsYou, useLaneQuestions, useNeeds } from "@/components/needs-you"
import { STUCK } from "@/components/overview/stage"
import { QABlock } from "@/components/qa-history"
import { Loaded, PageSkeleton } from "@/components/page"
import { PromptBar } from "@/components/prompt-bar"
import { RepoNameCard } from "@/components/repo-name-card"
import { Bubble, BubbleContent } from "@/components/optics/bubble"
import { Button } from "@/components/optics/button"
import { Card } from "@/components/optics/card"
import { MessageAvatar } from "@/components/optics/message"
import { Spinner } from "@/components/optics/spinner"
import { Tip, Tooltip, TooltipContent, TooltipTrigger } from "@/components/optics/tooltip"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Chat, ChatContent, ChatFooter, ChatScrollButton, ChatTurn, ChatViewport } from "@/components/optics/ai-elements/chat"
import { AIMessage, AIMessageContent } from "@/components/optics/ai-elements/message"
import { useMessageScroller, useMessageScrollerVisibility } from "@/components/optics/message-scroller"
import { ImagePreviewDialog, MessageImages, type PreviewImage } from "@/components/image-attachments"
import { IssuePicker, mergeDraftIssue, type SelectedIssue } from "@/components/issue-picker"
import { DEFAULT_MAX_ISSUES, resolveSources, revalidateIssueDraft } from "@/lib/github-issue"
import { buildTurnFormData } from "@/lib/image-attach"
import { formatTime } from "@/lib/format"
import { RequestFrame } from "@/components/request-frame"
import { Tile } from "@/components/ui-kit"
import { cantSendReason } from "@/lib/roles"
import { useApp } from "@/lib/store"
import { plainTitle } from "@/lib/text"
import { useActions, type RunAction } from "@/lib/use-actions"
import { useRequestPage } from "@/lib/use-request"
import { cn } from "@/lib/utils"

type Message = ConversationPage["messages"][number]

const turnPrefix = "turn-"

function Clamped({ children, fade }: { children: string; fade: string }) {
  const ref = useRef<HTMLDivElement>(null)
  const [long, setLong] = useState(false)
  const [open, setOpen] = useState(false)

  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const measure = () => setLong(el.scrollHeight > 360)
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(el)
    return () => observer.disconnect()
  }, [children])

  return (
    <div>
      <div ref={ref} className={cn("relative", long && !open && "max-h-80 overflow-hidden")}>
        <Markdown className="text-sm [&_p]:my-1.5 [&_p]:leading-6 [&_li]:leading-6 [&_p:first-child]:mt-0 [&_p:last-child]:mb-0 [&_h1]:text-2xl [&_h2]:text-base">
          {children}
        </Markdown>
        {long && !open && <div aria-hidden className={cn("pointer-events-none absolute inset-x-0 bottom-0 h-16 bg-gradient-to-t to-transparent", fade)} />}
      </div>
      {long && (
        <button
          type="button"
          onClick={() => setOpen((v) => !v)}
          aria-expanded={open}
          className="text-muted-foreground hover:text-foreground mt-2 rounded text-xs font-medium underline underline-offset-4 outline-none"
        >
          {open ? "Show less" : "Show the whole message"}
        </button>
      )}
    </div>
  )
}

function FactoryAvatar() {
  return (
    <MessageAvatar className="self-start bg-transparent">
      <BrandMark className="h-4" />
    </MessageAvatar>
  )
}

function cleanFactoryMessage(text: string, hasInlinePlan: boolean, stripQuestions = false): string {
  let cleaned = text
  if (hasInlinePlan) {
    cleaned = cleaned.replace(/\n*The plan is ready\. Read it in plain words in [^\n]+\. If it is right, confirm it and we start\./g, "")
  }
  if (stripQuestions) {
    const withoutWall = cleaned.replace(/\n*To start, I still need:[\s\S]*$/m, "").trim()
    if (withoutWall.length > 0) {
      cleaned = withoutWall
    }
  }
  return cleaned.trim() || text
}

type QuestionIndex = Map<string, ContextQuestion>

function questionIndex(messages: Message[]): QuestionIndex {
  const byId: QuestionIndex = new Map()
  for (const m of messages) for (const q of m.questions ?? []) if (q.id) byId.set(q.id, q)
  return byId
}

function askedUnanswered(messages: Message[], i: number): boolean {
  const next = messages[i + 1]
  return next?.from === "person" && !(next.answers && next.answers.length > 0)
}

function messageTitle(m: Message): string {
  return m.answers && m.answers.length > 0 ? `Answered ${m.answers.length} ${m.answers.length === 1 ? "question" : "questions"}` : plainTitle(m.text)
}

function Turn({
  m,
  hasInlinePlan,
  stripQuestions = false,
  questionsById,
  showAsked = false,
  detailed = false,
  onPreview,
}: {
  m: Message
  hasInlinePlan: boolean
  stripQuestions?: boolean
  questionsById: QuestionIndex
  showAsked?: boolean
  detailed?: boolean
  onPreview: (img: PreviewImage) => void
}) {
  if (m.from === "person") {
    const hasImages = Boolean(m.images && m.images.length > 0)
    if (m.answers && m.answers.length > 0) {
      return (
        <div className="grid min-w-0 gap-2">
          <QABlock answers={m.answers} byId={questionsById} writer={m.writer} ts={m.ts} detailed={detailed} />
          {hasImages && m.images && <MessageImages images={m.images} hasText={false} onPreview={onPreview} />}
        </div>
      )
    }
    return (
      <AIMessage from="user">
        <MessageAvatar className="bg-secondary text-secondary-foreground size-7 min-w-7 self-start text-xs font-semibold uppercase" aria-hidden>
          {m.writer.slice(0, 1)}
        </MessageAvatar>
        <AIMessageContent
          className="min-w-0 max-w-full *:data-[slot=bubble]:@max-xl:max-w-[94%]"
          header={
            <span>
              {m.writer}
              {m.ts > 0 && <time dateTime={new Date(m.ts * 1000).toISOString()}> · {formatTime(m.ts)}</time>}
              {m.delivery && <DeliveryMark delivery={m.delivery} />}
            </span>
          }
        >
          {m.text && <Clamped fade="from-muted">{m.text}</Clamped>}
          {hasImages && m.images && <MessageImages images={m.images} hasText={Boolean(m.text)} onPreview={onPreview} />}
        </AIMessageContent>
      </AIMessage>
    )
  }
  const asked = m.questions ?? []
  return (
    <div className="grid min-w-0 gap-3">
      <AIMessage from="assistant">
        <FactoryAvatar />
        <AIMessageContent header={<span>{m.writer}<ReplyStamp ts={m.ts} took={m.took} /></span>}>
          <Bubble variant="outline" className="@max-xl:max-w-[94%]">
            <BubbleContent>
              <Clamped fade="from-background">{cleanFactoryMessage(m.text, hasInlinePlan, stripQuestions || asked.length > 0)}</Clamped>
            </BubbleContent>
          </Bubble>
        </AIMessageContent>
      </AIMessage>
      {showAsked && asked.length > 0 && <QABlock questions={asked} byId={questionsById} detailed={detailed} />}
    </div>
  )
}

function DraftFiles({ path }: { path: string }) {
  return (
    <Tip label="The draft's files: srs.md and the change folder">
      <code tabIndex={0} className="bg-muted text-muted-foreground w-fit rounded px-1.5 py-0.5 font-mono text-xs">
        {path}
      </code>
    </Tip>
  )
}

function NotReady({ reason }: { reason: string }) {
  return <p className="text-muted-foreground text-sm text-pretty first-letter:uppercase">{reason}</p>
}

function MessageNav({ messages }: { messages: Message[] }) {
  const reduce = useReducedMotion() ?? false
  const { scrollToMessage } = useMessageScroller()
  const { visibleMessageIds } = useMessageScrollerVisibility()
  const people = messages.flatMap((m, i) => (m.from === "person" ? [{ m, i }] : []))
  if (people.length < 2) return null

  const inView = new Set(visibleMessageIds)
  const lit = people.map(({ i }, n) => {
    const end = people[n + 1]?.i ?? messages.length
    for (let k = i; k < end; k++) if (inView.has(`${turnPrefix}${k}`)) return true
    return n === people.length - 1 && inView.has("last")
  })

  return (
    <nav
      aria-label="Your messages"
      className="absolute top-1/2 left-0 z-10 flex max-h-full -translate-y-1/2 flex-col items-center gap-0.5 overflow-y-auto py-2 [scrollbar-width:none]"
    >
      {people.map(({ m, i }, n) => {
        const reply = messages.slice(i + 1, people[n + 1]?.i ?? messages.length).find((r) => r.from === "factory")
        const current = lit[n] === true
        return (
          <Tooltip key={i}>
            <TooltipTrigger
              render={
                <button
                  type="button"
                  aria-label={`Message ${n + 1} of ${people.length}: ${messageTitle(m).slice(0, 80)}`}
                  aria-current={current ? "true" : undefined}
                  onClick={() => scrollToMessage(`${turnPrefix}${i}`, { align: "start", behavior: reduce ? "auto" : "smooth" })}
                  className="group/dot grid size-6 place-items-center rounded-full outline-none"
                />
              }
            >
              <span
                aria-hidden
                className={cn(
                  "rounded-full transition-all",
                  current ? "bg-foreground size-2" : "bg-muted-foreground/40 group-hover/dot:bg-muted-foreground size-1.5",
                )}
              />
            </TooltipTrigger>
            <TooltipContent side="right" align="center" className="w-72">
              <p className="line-clamp-2 font-semibold">{messageTitle(m)}</p>
              {reply && <p className="text-muted-foreground line-clamp-3">{plainTitle(reply.text)}</p>}
              <p className="text-muted-foreground flex justify-between gap-3 text-[0.7rem]">
                <span>
                  {n + 1} of {people.length}
                </span>
                {m.ts > 0 && <time dateTime={new Date(m.ts * 1000).toISOString()}>{formatTime(m.ts)}</time>}
              </p>
            </TooltipContent>
          </Tooltip>
        )
      })}
    </nav>
  )
}

type ComposerAction = { kind: "decide" } | { kind: "accept" } | { kind: "human"; hint: string } | { kind: "none" }

function composerAction(d: ConversationPage): ComposerAction {
  if (d.canDecide) return { kind: "decide" }
  if (d.hasSuggestions) return { kind: "accept" }
  if (d.gate.open && d.messages.some((m) => m.from === "factory")) {
    return { kind: "human", hint: "Only you can decide what remains. Answer in your own words above." }
  }
  return { kind: "none" }
}

function IssueEditor({
  d,
  id,
  pending,
  run,
  cap: initialCap,
  onClose,
}: {
  d: ConversationPage
  id: string
  pending: boolean
  run: RunAction
  cap: number
  onClose: () => void
}) {
  const attached = resolveSources(d.sources, d.source)
  const repoSlug = d.repository?.slug
  const [serverCaps, setServerCaps] = useState<Record<string, number>>({})
  const cap = (repoSlug ? serverCaps[repoSlug.toLowerCase()] : undefined) ?? initialCap
  const blocked = pending || d.busy

  const [issues, setIssues] = useState<SelectedIssue[]>(attached)
  const [draft, setDraft] = useState("")
  const [note, setNote] = useState("")
  const [error, setError] = useState<string | null>(null)
  const inFlight = useRef(false)

  const save = async (e: FormEvent) => {
    e.preventDefault()
    if (inFlight.current || blocked) return
    const merged = mergeDraftIssue(issues, draft, repoSlug, cap)
    if (merged.error !== null) {
      setError(merged.error)
      return
    }
    inFlight.current = true
    try {
      const form: Form = {}
      if (merged.issues.length > 0) {
        form.issue = merged.issues.map((i) => i.ref)
      }
      const trimmedNote = note.trim()
      if (trimmedNote) {
        form.note = trimmedNote
      }
      const notice = merged.issues.length === 0 ? "Cleared attached issues." : "Updated attached issues."
      const ok = await run(`/api/c/${id}/issues`, form, notice)
      if (ok) {
        setDraft("")
        setNote("")
        setError(null)
        onClose()
      }
    } finally {
      inFlight.current = false
    }
  }

  return (
    <Card className="mb-2 gap-3 p-3">
      <form onSubmit={(e) => void save(e)} className="grid gap-3">
        <IssuePicker
          repo={repoSlug}
          issues={issues}
          onChange={(next) => {
            setIssues(next)
            setError(null)
          }}
          onCapChange={(repo, nextCap) => {
            setServerCaps((prev) => ({ ...prev, [repo.toLowerCase()]: nextCap }))
          }}
          draftValue={draft}
          onDraftChange={(next) => {
            setDraft(next)
            setError((cur) => revalidateIssueDraft(next, cur, repoSlug))
          }}
          maxIssues={cap}
          inputId="edit-conversation-issue"
          label="Attached GitHub issues"
          externalError={error}
          disabled={blocked}
        />
        <div className="grid gap-1.5">
          <Label htmlFor="edit-issues-note" className="text-muted-foreground text-xs font-medium">
            Note for the Context creator (optional)
          </Label>
          <Input
            id="edit-issues-note"
            value={note}
            disabled={blocked}
            onChange={(e) => setNote(e.target.value)}
            placeholder="Explain why you added, removed, or replaced these issues"
            autoComplete="off"
          />
        </div>
        <div className="flex flex-wrap items-center justify-end gap-2">
          <Button type="button" variant="ghost" size="sm" disabled={blocked} onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" size="sm" disabled={blocked}>
            Save issues
          </Button>
        </div>
      </form>
    </Card>
  )
}

function InheritedChoices({ choices, editable }: { choices: ConversationPage["mustHaves"]; editable?: boolean }) {
  const carried = choices?.filter((choice) => choice.inherited)
  if (!carried?.length) return null
  return (
    <details className="group/choices min-w-0 border-y py-2">
      <summary className="text-muted-foreground hover:text-foreground flex min-h-7 list-none items-center gap-2 rounded-sm text-sm font-medium [&::-webkit-details-marker]:hidden">
        <CaretRight className="size-3.5 shrink-0 group-open/choices:rotate-90" aria-hidden />
        Choices from the last build
        <span className="tabular-nums">{carried.length}</span>
      </summary>
      <div role="region" aria-label="Choices carried over" tabIndex={0} className="my-2 max-h-48 overflow-auto">
        <dl className="divide-y text-sm">
          {carried.map((choice) => (
            <div key={choice.key} className="grid gap-1 py-2 [overflow-wrap:anywhere]">
              <dt className="font-medium">{choice.label}</dt>
              <dd className="text-muted-foreground">{choice.summary}</dd>
            </div>
          ))}
        </dl>
      </div>
      {editable && <p className="text-muted-foreground pb-2 text-sm">Tell the factory in chat if you want to change any of these choices.</p>}
    </details>
  )
}

function Conversation({
  d,
  id,
  detailed,
  pendingPath,
  run,
}: {
  d: ConversationPage
  id: string
  detailed: boolean
  pendingPath: string | null
  run: RunAction
}) {
  const [preview, setPreview] = useState<PreviewImage | null>(null)
  const [editingIssues, setEditingIssues] = useState(false)
  const [projectNameDraft, setProjectNameDraft] = useState<string | null>(null)
  const [skipMockUI, setSkipMockUI] = useState(false)
  const projectName = projectNameDraft ?? d.suggestedRepoName ?? ""
  const setProjectName = (v: string) => setProjectNameDraft(v)
  const { data: liveAgent } = useLive<Agent>("/api/agent", 15000)
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)
  const askHalted = d.paused?.job === "ask" || d.stopped?.job === "ask"
  const working = d.job === "ask" || (d.busy && !askHalted)
  const anyWorking = working || d.busy || d.building || Boolean(d.activity)
  const interrupted = d.pending && !d.busy && d.job === "" && !d.paused && !d.stopped
  const navShown = d.messages.filter((m) => m.from === "person").length >= 2
  const composer = !d.confirmed && d.access.editor
  const chatFrame = useChatScrollbar<HTMLDivElement>(composer)
  const pending = pendingPath !== null
  const confirming = pendingPath === `/api/c/${id}/confirm`
  const answering = pendingPath === `/api/c/${id}/answer`
  const blocked = pending || d.busy
  const action = composerAction(d)
  const attachedIssues = resolveSources(d.sources, d.source)
  const issueCap = d.maxIssues && d.maxIssues > 0 ? d.maxIssues : DEFAULT_MAX_ISSUES
  const hasInlinePlan = Boolean(d.plain || d.confirmedPlain)
  const offline = d.offline === true
  const showDraftRepoCard = !d.bound && !d.confirmed && !d.project && d.access.editor && !offline
  const mockUIGatePassed = !d.mockUI || d.mockUI.approved || skipMockUI
  const showPlanCard = Boolean(d.plain) && mockUIGatePassed
  const activeQuestions = d.questions ?? []
  const stripActiveQuestionWall = !d.busy && !working && !d.plain && activeQuestions.length > 0
  const questionsById = questionIndex(d.messages)
  const lastFactoryIdx = d.messages.reduce((acc, m, i) => (m.from !== "person" ? i : acc), -1)
  const reduceMotion = useReducedMotion() ?? false
  const { parts, commands } = useNeeds(id, d.lanes)
  const paused = d.waitPaused ? d.now : ""
  const laneQuestions = useLaneQuestions(id, paused !== "")
  const needsYou = parts.length > 0 || commands.length > 0
  const showFailures = !anyWorking && laneQuestions.length === 0
  const stuckShown = parts.some((p) => p.state === STUCK)
  const failedPhase = failedPhaseOf(d)
  const nextAnchor = useRef<HTMLDivElement>(null)
  const nextKey = `${d.messages.length}|${laneQuestions.map((q) => q.id).join(",")}`
  useEffect(() => {
    if (composer) return
    nextAnchor.current?.scrollIntoView({ block: "start", behavior: reduceMotion ? "auto" : "smooth" })
  }, [composer, nextKey, reduceMotion])

  const sendQuick = (form: { text: string; decide?: string; redraw_mock?: string }, notice: string) => {
    if (blocked) return
    void run(`/api/c/${id}/answer`, buildTurnFormData(form, []), notice)
  }

  const retry = retryFailed(d, id, projectName, run)
  const retryLabel = retry?.label
  const onRetryFailed = retry?.retry

  const workControls = <WorkControls d={d} id={id} interrupted={interrupted} pendingPath={pendingPath} run={run} />

  if (!composer) {
    return (
      <div className="@container w-full min-w-0 pb-18">
        <ConversationColumns>
          <div className="w-full min-w-0 space-y-4">
            {offline && <OfflineBanner />}
            <InheritedChoices choices={d.mustHaves} />
            {d.messages.length > 0 && (
              <Tile id="transcript" title="Transcript" meta={d.messages.length}>
                <div className="space-y-4">
                  {d.messages.map((m, i) => (
                    <Turn
                      key={`${m.turn}-${i}`}
                      m={m}
                      hasInlinePlan={hasInlinePlan}
                      questionsById={questionsById}
                      showAsked={askedUnanswered(d.messages, i)}
                      detailed={detailed}
                      onPreview={setPreview}
                    />
                  ))}
                </div>
              </Tile>
            )}
            <ConfirmedPlanCard d={d} />
            <div ref={nextAnchor} className="scroll-mt-4 space-y-4 empty:hidden">
              {!d.job && workControls}
              {showFailures && (
                <FailedBanner
                  conversationId={id}
                  failed={d.failed}
                  phase={failedPhase}
                  details={d.failedLines ?? d.activity?.lines}
                  onRetry={onRetryFailed}
                  retryLabel={retryLabel}
                  retryDisabled={blocked}
                />
              )}
              {showFailures && d.buildFailed !== d.failed && (
                <FailedBanner
                  conversationId={id}
                  failed={d.buildFailed ?? ""}
                  lead="The build stopped with an error"
                  phase="build"
                  details={d.buildFailedLines ?? d.activity?.lines}
                  onRetry={d.access.run && d.bound && !stuckShown ? () => void run(`/api/c/${id}/build`, {}, "The build has started.") : undefined}
                  retryLabel="Retry build"
                  retryDisabled={pending}
                />
              )}
              <LiveActivityCard d={d}>{d.job && workControls}</LiveActivityCard>
              <NeedsYou id={id} lanes={d.lanes} access={d.access} working={anyWorking} pending={pending} run={run} paused={paused} />
              {!d.confirmed && !d.busy && d.plain && d.mockUI && (
                <MockUIStudio
                  id={id}
                  mockUI={d.mockUI}
                  repoSlug={projectName || d.suggestedRepoName || "preview"}
                  canApprove={d.access.acceptor}
                  disabled={blocked}
                  run={run}
                  onSendFeedback={(txt) => sendQuick({ text: txt, redraw_mock: "1" }, "Sent UI feedback.")}
                  onSkipToPlan={() => setSkipMockUI(true)}
                />
              )}
              {!d.confirmed &&
                !d.busy &&
                (showPlanCard ? (
                  <Plan d={d} id={id} pending={pending} confirming={confirming} run={run} name={projectName} onNameChange={setProjectName} />
                ) : (
                  !d.plain && !working && !interrupted && activeQuestions.length === 0 && d.gate.reason && <NotReady reason={d.gate.reason} />
                ))}
              {!offline && <DeliveryWorkspace d={d} id={id} detailed={detailed} pending={pending} working={anyWorking} needsYou={needsYou} run={run} />}
            </div>
            {detailed && d.draft && <DraftFiles path={d.draft} />}
            <ImagePreviewDialog image={preview} onClose={() => setPreview(null)} />
          </div>
        </ConversationColumns>
      </div>
    )
  }

  return (
    <div ref={chatFrame} className="@container flex min-h-0 w-full flex-1 flex-col">
      <ConversationColumns fill>
        <Chat className="min-w-0 flex-1">
          <div className="relative flex min-h-0 flex-1 flex-col">
            <MessageNav messages={d.messages} />
            <ChatViewport aria-label="Conversation" className="[scrollbar-color:var(--color-border)_transparent] [scrollbar-gutter:stable] [scrollbar-width:thin]">
              <ChatContent className={cn("py-4 pr-4 pl-0", navShown && "pl-7")}>
                {d.messages.map((m, i) => (
                  <ChatTurn key={`${m.turn}-${i}`} messageId={`${turnPrefix}${i}`} scrollAnchor={m.from === "person"}>
                    <Turn
                      m={m}
                      hasInlinePlan={hasInlinePlan}
                      stripQuestions={stripActiveQuestionWall && i === lastFactoryIdx}
                      questionsById={questionsById}
                      showAsked={askedUnanswered(d.messages, i)}
                      detailed={detailed}
                      onPreview={setPreview}
                    />
                  </ChatTurn>
                ))}
                <ChatTurn messageId="last" className="space-y-4 empty:hidden">
                  {showDraftRepoCard && (
                    <RepoNameCard
                      id={id}
                      suggestedName={d.suggestedRepoName || "new-project"}
                      confirmed={Boolean(d.repoConfirmed)}
                      githubOwner={d.githubOwner}
                      value={projectName}
                      onValueChange={setProjectName}
                      disabled={blocked}
                      saving={pendingPath === `/api/c/${id}/repo-name`}
                      run={run}
                    />
                  )}
                  <LiveActivityCard d={d}>{d.job && workControls}</LiveActivityCard>
                  <FailedBanner
                    conversationId={id}
                    failed={d.failed}
                    phase={failedPhase}
                    details={d.failedLines ?? d.activity?.lines}
                    onRetry={onRetryFailed}
                    retryLabel={retryLabel}
                    retryDisabled={blocked}
                  />
                  {!d.busy && d.plain && d.mockUI && (
                    <MockUIStudio
                      id={id}
                      mockUI={d.mockUI}
                      repoSlug={projectName || d.suggestedRepoName || "preview"}
                      canApprove={d.access.acceptor}
                      disabled={blocked}
                      run={run}
                      onSendFeedback={(txt) => sendQuick({ text: txt, redraw_mock: "1" }, "Sent UI feedback.")}
                      onSkipToPlan={() => setSkipMockUI(true)}
                    />
                  )}
                  {!d.busy && !d.plain && d.mockUI && d.mockUI.screens.length > 0 && (
                    <MockUIStudio
                      id={id}
                      mockUI={d.mockUI}
                      repoSlug={projectName || d.suggestedRepoName || "preview"}
                      canApprove={false}
                      earlyPreview
                      disabled={blocked}
                      run={run}
                      onSendFeedback={(txt) => sendQuick({ text: txt, redraw_mock: "1" }, "Sent UI feedback.")}
                      onSkipToPlan={() => setSkipMockUI(true)}
                    />
                  )}
                  {!d.busy &&
                    (showPlanCard ? (
                      <Plan d={d} id={id} pending={pending} confirming={confirming} run={run} name={projectName} onNameChange={setProjectName} />
                    ) : (
                      !d.plain && !working && !interrupted && activeQuestions.length === 0 && d.gate.reason && <NotReady reason={d.gate.reason} />
                    ))}
                  {!d.busy && !working && !d.plain && activeQuestions.length > 0 && (
                    <InteractiveQuestionCard
                      key={`${d.messages.length}-${activeQuestions.map((q) => q.id ?? q.text).join("|")}`}
                      questions={activeQuestions}
                      canDecide={d.canDecide}
                      hasSuggestions={d.hasSuggestions}
                      disabled={blocked}
                      sending={answering}
                      onSubmitAnswer={(txt) => sendQuick({ text: txt }, "Answer sent.")}
                      onDecideForMe={() => sendQuick({ text: "", decide: "1" }, "The factory will decide.")}
                      onAcceptAll={() => sendQuick({ text: "yes" }, "Sent.")}
                    />
                  )}
                  <NeedsYou id={id} lanes={d.lanes} access={d.access} working={anyWorking} pending={pending} run={run} paused={paused} />
                  {!offline && <DeliveryWorkspace d={d} id={id} detailed={detailed} pending={pending} working={anyWorking} run={run} />}
                  {detailed && d.draft && <DraftFiles path={d.draft} />}
                </ChatTurn>
              </ChatContent>
            </ChatViewport>
          </div>
          <ChatScrollButton />
          <ChatFooter className={cn("pr-[calc(var(--chat-scrollbar,0px)+1rem)] pb-[max(0.75rem,env(safe-area-inset-bottom))] pl-0", navShown && "pl-7")}>
            {offline && <OfflineBanner />}
            {!d.job && !offline && workControls}
            <InheritedChoices choices={d.mustHaves} editable={d.access.run} />
            <>
              {editingIssues && !offline && (
                <IssueEditor
                  key={attachedIssues.map((i) => i.ref).join(",")}
                  d={d}
                  id={id}
                  pending={pending}
                  run={run}
                  cap={issueCap}
                  onClose={() => setEditingIssues(false)}
                />
              )}
              <PromptBar
                mode="reply"
                operator={operator}
                disabled={!d.access.run}
                disabledReason={d.access.run ? undefined : (d.access.reason ?? cantSendReason(d.access.role))}
                agent={liveAgent}
                lockedProject={d.project}
                locked={blocked}
                lockedReason={
                  d.busy
                    ? "The factory is working on this. Buttons unlock when it finishes; you can keep typing."
                    : "Sending your last message. Buttons unlock in a moment; you can keep typing."
                }
                onPreview={setPreview}
                note={action.kind === "human" ? action.hint : null}
                attachmentsOff={offline ? "Pictures, files and issues need the factory, which is unreachable" : undefined}
                onEditIssues={offline ? undefined : () => setEditingIssues((o) => !o)}
                issueCount={attachedIssues.length}
                issueCap={issueCap}
                replyActions={
                  <>
                    {action.kind === "decide" && (
                      <Button
                        type="button"
                        variant="secondary"
                        size="sm"
                        disabled={blocked}
                        aria-busy={answering}
                        onClick={() => sendQuick({ text: "", decide: "1" }, "The factory will decide.")}
                      >
                        {answering ? <Spinner size="size-4" aria-hidden /> : <MagicWand aria-hidden />} Decide for me
                      </Button>
                    )}
                    {action.kind === "accept" && (
                      <Button
                        type="button"
                        variant="secondary"
                        size="sm"
                        disabled={blocked}
                        aria-busy={answering}
                        onClick={() => sendQuick({ text: "yes" }, "Sent.")}
                      >
                        {answering ? <Spinner size="size-4" aria-hidden /> : <CheckCircle aria-hidden />} Accept suggestions
                      </Button>
                    )}
                  </>
                }
                onSubmitReply={({ text, images }) => run(`/api/c/${id}/answer`, buildTurnFormData({ text }, images), "Sent.")}
              />
            </>
          </ChatFooter>
        </Chat>
      </ConversationColumns>
      <ImagePreviewDialog image={preview} onClose={() => setPreview(null)} />
    </div>
  )
}

export function ConversationTab() {
  const { id, detailed, page } = useRequestPage<ConversationPage>("")
  const { pendingPath, run } = useActions(page.refetch)
  const fill = Boolean(page.data && !page.data.confirmed && page.data.access.editor)

  return (
    <RequestFrame id={id} page={page} fill={fill}>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => <Conversation key={id} d={d} id={id} detailed={detailed} pendingPath={pendingPath} run={run} />}
      </Loaded>
    </RequestFrame>
  )
}
