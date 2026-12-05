export type ErrorPhase = "ask" | "confirm" | "build" | "release" | "preview" | "load"

export type ProblemSummary = {
  what: string
  why: string
  nextAction: string
}

export type ErrorGuidance = ProblemSummary & {
  title: string
  summary: string
  steps: string[]
  category: string
  suggestedLink?: { label: string; to: string }
  canRetry: boolean
  canReload?: boolean
  raw: string
}

export type ClassifyOptions = {
  status?: number
  phase?: ErrorPhase
  isOperator?: boolean
  hasDetails?: boolean
}

function makeGuidance(input: {
  category: string
  what: string
  why: string
  nextAction: string
  steps?: string[]
  suggestedLink?: { label: string; to: string }
  canRetry: boolean
  canReload?: boolean
  raw: string
}): ErrorGuidance {
  const steps = input.steps && input.steps.length > 0 ? input.steps : [input.nextAction]
  return {
    ...input,
    title: input.what,
    summary: input.why,
    steps,
  }
}

function defaultWhat(phase?: ErrorPhase): string {
  switch (phase) {
    case "ask":
      return "Your message could not be processed."
    case "confirm":
      return "Setup and confirmation could not finish."
    case "build":
      return "The build stopped with an error."
    case "release":
      return "The release step could not finish."
    case "preview":
      return "The preview did not start."
    case "load":
      return "This page could not be loaded."
    default:
      return "The last action did not go through."
  }
}

export function classifyError(raw: string, opts: ClassifyOptions = {}): ErrorGuidance {
  const message = raw.trim()
  const { status, phase, isOperator = false } = opts

  if (status === 0 || /could not be reached|failed to fetch|networkerror|network error|econnrefused/i.test(message)) {
    const nextAction = isOperator
      ? "Check your network connection and confirm the factory server is running, then reload or try again."
      : "Check your internet connection, then reload the page or try again."
    return makeGuidance({
      category: "network",
      what: "The factory could not be reached.",
      why: "Your browser could not connect to the factory right now.",
      nextAction,
      steps: isOperator
        ? [
            "Check your network connection and confirm the factory server is running.",
            "Reload the page or try again.",
          ]
        : [
            "Check your internet connection, then reload the page or try again.",
            "If it still does not connect, wait a moment or ask an Operator for help.",
          ],
      canRetry: true,
      canReload: true,
      raw: message,
    })
  }

  if (status === 401 || /^sign in$/i.test(message)) {
    return makeGuidance({
      category: "auth",
      what: "Your session expired.",
      why: "You need to sign in again before continuing.",
      nextAction: "Sign in again, then return to this conversation and retry the step.",
      steps: [
        "Sign in again to refresh your session.",
        "Return to this conversation and retry the step.",
      ],
      suggestedLink: { label: "Sign in", to: "/signin" },
      canRetry: false,
      canReload: true,
      raw: message,
    })
  }

  if (status === 403 && /out of date|reload/i.test(message)) {
    return makeGuidance({
      category: "csrf",
      what: "This page is out of date.",
      why: "Your security session expired or changed in another tab.",
      nextAction: "Reload this page to refresh your session, then try your action again.",
      steps: [
        "Reload this page to get a fresh session.",
        "Try your action again.",
      ],
      canRetry: false,
      canReload: true,
      raw: message,
    })
  }

  if (status === 403 || /only an editor|only the person who accepts|only an operator|not an editor/i.test(message)) {
    const nextAction = isOperator
      ? "Update your project access under People and teams, then try again."
      : "Ask the conversation opener or an Operator to take this step or update your access."
    return makeGuidance({
      category: "permission",
      what: "You do not have permission for this action.",
      why: "Your current role on this project does not allow this step.",
      nextAction,
      steps: [
        "Check whether you need Editor, Acceptor, or Operator access for this step.",
        nextAction,
      ],
      suggestedLink: isOperator ? { label: "People and teams", to: "/access" } : undefined,
      canRetry: false,
      raw: message,
    })
  }

  if (status === 404 || /^not found$/i.test(message)) {
    return makeGuidance({
      category: "not-found",
      what: "Conversation or page not found.",
      why: "This conversation may have been removed or your current account may not have access to it.",
      nextAction: "Check the link or return to the Conversations list.",
      steps: [
        "Check the link or return to the Conversations list.",
        "If you switched accounts recently, confirm you are signed in with the right email.",
      ],
      suggestedLink: { label: "Back to conversations", to: "/" },
      canRetry: false,
      raw: message,
    })
  }

  if (/still working on the last action|blocked by a running job|still working on this/i.test(message) || (status === 409 && /wait for it|running/i.test(message))) {
    return makeGuidance({
      category: "busy",
      what: "Another step is still running.",
      why: "The factory only runs one action at a time on a conversation so changes stay consistent.",
      nextAction: "Wait for the active step to finish, or use Pause or Stop if you want to cancel it.",
      steps: [
        "Wait for the active step in Live Activity to finish.",
        "Or use Pause / Stop below if you want to cancel it and start over.",
      ],
      canRetry: true,
      raw: message,
    })
  }

  if (/^exit status \d+$/i.test(message)) {
    const nextAction =
      phase === "ask"
        ? "Retry your last message, or send a shorter, clearer message in the chat."
        : phase === "confirm"
          ? "Retry setup and confirmation, or send a message to adjust the plan first."
          : "Try this step again, or report a problem if it keeps happening."
    const steps =
      phase === "ask"
        ? [
            "Retry your last message.",
            "Or send a shorter, clearer message in the chat.",
            "If it keeps happening, report a problem below.",
          ]
        : phase === "confirm"
          ? [
              "Retry setup and confirmation.",
              "Or send a message to adjust the plan first.",
              "If it keeps happening, report a problem below.",
            ]
          : [
              "Try this step again.",
              "If it keeps happening, report a problem below.",
            ]
    return makeGuidance({
      category: "run-stopped",
      what: defaultWhat(phase),
      why: "The factory stopped unexpectedly before finishing this step.",
      nextAction,
      steps,
      canRetry: true,
      raw: message,
    })
  }

  if (/project gate|is red on the base|bootstrap|not a git repository|has no .* branch|half bootstrapped|spec files were not committed/i.test(message)) {
    const nextAction = isOperator
      ? "Fix the failing check on the project's base branch, then click Try again."
      : "Ask an Operator to fix the failing project check, then click Try again."
    return makeGuidance({
      category: "project-gate",
      what: "Project setup or base checks failed.",
      why: "Before building, the factory runs your project's base checks and one of them did not pass.",
      nextAction,
      steps: isOperator
        ? [
            "Fix the failing check on the project's base branch.",
            "Once it is fixed, click Try again below to run setup and start the build.",
          ]
        : [
            "Ask an Operator to check and fix the failing project check.",
            "Once it is fixed, click Try again below to continue, or share feedback if you need help.",
          ],
      canRetry: true,
      raw: message,
    })
  }

  if (/docker|colima|cage|daemon|container/i.test(message)) {
    const nextAction = isOperator
      ? "Confirm the build environment is running on the factory host, then retry this step."
      : "Wait a moment and retry this step, or ask an Operator for help if it keeps failing."
    return makeGuidance({
      category: "container-runtime",
      what: "The build environment is unavailable.",
      why: "The factory's isolated build environment is not responding right now.",
      nextAction,
      steps: isOperator
        ? [
            "Confirm the build environment is running on the factory host.",
            "Wait a moment until it responds, then retry this step.",
          ]
        : [
            "Wait a moment and retry this step.",
            "If it keeps failing, ask an Operator to check the factory or share feedback.",
          ],
      canRetry: true,
      raw: message,
    })
  }

  if (/github actions (?:worker )?job|cloud worker job|workflow run/i.test(message)) {
    const nextAction = isOperator
      ? "Check that GitHub and your AI tool are connected under Connections, then retry this step."
      : "Try this step again in a moment, or ask an Operator to check it if it keeps failing."
    return makeGuidance({
      category: "cloud-worker",
      what: "Background job could not finish.",
      why: "The background worker stopped before it could finish this step.",
      nextAction,
      steps: isOperator
        ? [
            "Check that GitHub and your AI tool are connected under Your connections.",
            "Retry this step once the connection looks healthy.",
          ]
        : [
            "Try this step again in a moment.",
            "If it keeps failing, ask an Operator to check it or share feedback.",
          ],
      suggestedLink: isOperator ? { label: "Open Connections", to: "/connections" } : undefined,
      canRetry: true,
      raw: message,
    })
  }

  if (phase === "preview" && !/gh auth|authenticat|not logged in/i.test(message)) {
    return makeGuidance({
      category: "preview",
      what: defaultWhat(phase),
      why: "The test site could not be launched right now.",
      nextAction: "Try starting the preview again in a moment, or ask an Operator to take a look.",
      steps: [
        "Try starting the preview again in a moment.",
        "If it keeps failing, share feedback or ask an Operator to take a look.",
      ],
      canRetry: true,
      raw: message,
    })
  }

  if (/github|gh auth|\bissue\b|repository/i.test(message)) {
    const nextAction = isOperator
      ? "Check GitHub authentication and repository permissions in Connections, then retry."
      : "Verify the repository or issue reference, or ask an Operator to check GitHub in Connections."
    return makeGuidance({
      category: "github",
      what: "GitHub or repository error.",
      why: "The factory could not read or update the connected GitHub repository or attached issues.",
      nextAction,
      steps: [
        nextAction,
        "Retry once access is confirmed.",
      ],
      suggestedLink: isOperator ? { label: "Open Connections", to: "/connections" } : undefined,
      canRetry: true,
      raw: message,
    })
  }

  if (status === 503 && /database.*monthly plan quota/i.test(message)) {
    return makeGuidance({
      category: "database-quota",
      what: "Database quota reached.",
      why: "This project's database has reached its monthly plan limit.",
      nextAction: "Wait for the monthly quota to reset or ask an Operator to upgrade the database plan.",
      canRetry: false,
      raw: message,
    })
  }

  if (
    status === 429 ||
    /\bagy\b|\bomp\b|\bclaude\b|session ended|quota|rate limit|api key|not logged in|credential|unauthorized|\btokens?\b|model.*not|\bharness\b/i.test(message)
  ) {
    const nextAction = isOperator
      ? "Open Connections to check your AI connection or switch to another model, then retry."
      : "Ask an Operator to check the model credentials or usage limit in Connections, then retry."
    return makeGuidance({
      category: "ai-provider",
      what: "AI model or authentication error.",
      why: "The AI session could not finish, usually due to an expired sign-in, missing key, or usage limit.",
      nextAction,
      steps: [
        nextAction,
        "Once credentials or quota are ready, retry the step.",
      ],
      suggestedLink: isOperator ? { label: "Open Connections", to: "/connections" } : undefined,
      canRetry: true,
      raw: message,
    })
  }

  if (/start gate is open|spec gate|confirm the conversation first|not been worked into the draft|name the project/i.test(message)) {
    return makeGuidance({
      category: "gate-open",
      what: "The plan is not ready to confirm yet.",
      why: "Some required details still need your input before building can start.",
      nextAction: "Answer any open questions in the chat below or name the project, then confirm again.",
      steps: [
        "Answer any open questions in the chat box below (or click Decide for me / Accept suggestions).",
        "If naming a new project, enter a lower-case name with dashes, then confirm.",
      ],
      canRetry: true,
      raw: message,
    })
  }

  if (status === 504 || /timed out|timeout/i.test(message)) {
    const nextAction =
      phase === "load"
        ? "Try loading the page again, or share feedback if it keeps failing."
        : "Try running the step again, or send a smaller request in the chat."
    return makeGuidance({
      category: "timeout",
      what: "The operation timed out.",
      why: phase === "load" ? "This page took too long to respond." : "This step took longer than expected and stopped.",
      nextAction,
      steps: phase === "load"
        ? ["Try loading the page again.", "If it keeps failing, share feedback so the team can look into it."]
        : ["Try running the step again.", "Or send a smaller request in the chat, or ask an Operator if it keeps timing out."],
      canRetry: true,
      raw: message,
    })
  }

  if ((status !== undefined && status >= 500) || /panic:|something went wrong|could not finish this request/i.test(message)) {
    const nextAction =
      phase === "load"
        ? "Try again in a moment, or report a problem if it keeps failing."
        : "Try again in a moment, or ask an Operator to take a look if it keeps failing."
    return makeGuidance({
      category: "server",
      what: "Factory server error.",
      why: phase === "load" ? "The factory ran into an internal problem while loading this page." : "The factory ran into an internal problem while running this step.",
      nextAction,
      steps: phase === "load"
        ? ["Try again in a moment.", "If it keeps failing, use Report a problem to include the request details."]
        : ["Try again in a moment.", "If it keeps failing, share feedback or ask an Operator to take a look."],
      canRetry: true,
      canReload: true,
      raw: message,
    })
  }

  return makeGuidance({
    category: "unknown",
    what: defaultWhat(phase),
    why: "Something unexpected interrupted this step before it could finish.",
    nextAction: "Try the action again, or send a follow-up message in the chat.",
    steps: [
      "Try the action again using the button below.",
      "Or send a follow-up message in the chat, or share feedback if it keeps failing.",
    ],
    canRetry: true,
    raw: message,
  })
}
