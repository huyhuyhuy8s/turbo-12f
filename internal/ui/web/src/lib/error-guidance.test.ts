import { expect, test } from "vite-plus/test"

import { classifyError } from "@/lib/error-guidance"

test("classifyError classifies project gate and bootstrap errors with actionable steps", () => {
  const g = classifyError("project gate did not pass (unit): unit exited 1: assertion failed", { phase: "confirm" })
  expect(g.category).toBe("project-gate")
  expect(g.title).toContain("Project setup")
  expect(g.steps.length).toBeGreaterThanOrEqual(2)
  expect(g.canRetry).toBe(true)
})

test("classifyError classifies AI provider errors differently for operators vs members", () => {
  const op = classifyError("agy session ended failed: quota exceeded", { isOperator: true })
  expect(op.category).toBe("ai-provider")
  expect(op.suggestedLink).toEqual({ label: "Open Connections", to: "/connections" })

  const member = classifyError("agy session ended failed: quota exceeded", { isOperator: false })
  expect(member.category).toBe("ai-provider")
  expect(member.suggestedLink).toBeUndefined()
  expect(member.steps[0]).toMatch(/Operator/i)
})

test("classifyError classifies container runtime, github, network, auth, csrf, conflict, timeout, and fallback errors", () => {
  expect(classifyError("colima daemon is not running").category).toBe("container-runtime")
  expect(classifyError("gh auth token missing for GitHub").category).toBe("github")
  expect(classifyError("GitHub Actions job ended with failure").category).toBe("cloud-worker")
  expect(
    classifyError(
      'GitHub Actions worker job failed at step "Build factory binaries" (https://github.com/cone-labs/turbo-12f/actions/runs/46132321500)',
      { isOperator: true },
    ).category,
  ).toBe("cloud-worker")
  expect(classifyError("The factory could not be reached.", { status: 0 }).category).toBe("network")
  expect(classifyError("sign in", { status: 401 }).suggestedLink?.to).toBe("/signin")
  expect(classifyError("this page is out of date; reload it", { status: 403 }).canReload).toBe(true)
  expect(classifyError("not found", { status: 404 }).suggestedLink?.to).toBe("/")
  expect(classifyError("the factory is still working on the last action", { status: 409 }).category).toBe("busy")
  expect(classifyError("timed out waiting", { status: 504 }).category).toBe("timeout")

  const unknown = classifyError("unexpected glitch", { phase: "build" })
  expect(unknown.category).toBe("unknown")
  expect(unknown.what).toBe("The build stopped with an error.")
  expect(unknown.why).not.toContain("unexpected glitch")
  expect(unknown.nextAction).toBeTruthy()
  expect(unknown.canRetry).toBe(true)
})

test("a bare exit status explains what happened, why, and plain user next steps without pointing to Technical details", () => {
  const ask = classifyError("exit status 1", { phase: "ask" })
  expect(ask.category).toBe("run-stopped")
  expect(ask.what).toBe("Your message could not be processed.")
  expect(ask.why).toBe("The factory stopped unexpectedly before finishing this step.")
  expect(ask.nextAction).toMatch(/Retry your last message/i)
  expect(`${ask.what} ${ask.why} ${ask.nextAction} ${ask.steps.join(" ")}`).not.toMatch(/Technical details|exit status/i)

  const confirm = classifyError("exit status 2", { phase: "confirm" })
  expect(confirm.category).toBe("run-stopped")
  expect(confirm.what).toBe("Setup and confirmation could not finish.")
  expect(confirm.why).toBe("The factory stopped unexpectedly before finishing this step.")
  expect(confirm.nextAction).toMatch(/Retry setup and confirmation/i)
  expect(`${confirm.what} ${confirm.why} ${confirm.nextAction} ${confirm.steps.join(" ")}`).not.toMatch(/Technical details|exit status/i)
})

test("every classified error populates plain what, why, and nextAction without raw codes or Technical details instructions", () => {
  const samples = [
    classifyError("exit status 1", { phase: "ask" }),
    classifyError("exit status 1", { phase: "ask", hasDetails: false }),
    classifyError("project gate did not pass", { phase: "confirm" }),
    classifyError("colima daemon is not running", { phase: "build" }),
    classifyError("GitHub Actions worker job failed", { phase: "build" }),
    classifyError("port 5173 is busy", { phase: "preview" }),
    classifyError("timed out waiting", { status: 504, phase: "ask" }),
    classifyError("HTTP 500 internal panic: nil pointer", { status: 500, phase: "build" }),
    classifyError("unexpected glitch", { phase: "ask" }),
  ]
  for (const g of samples) {
    expect(g.what.trim().length).toBeGreaterThan(0)
    expect(g.why.trim().length).toBeGreaterThan(0)
    expect(g.nextAction.trim().length).toBeGreaterThan(0)
    const userText = `${g.what} ${g.why} ${g.nextAction} ${g.steps.join(" ")}`
    expect(userText).not.toMatch(/Technical details|exit status|nil pointer|port 5173|t12 ui/i)
  }
})

test("a preview failure keeps raw port diagnostics out of user copy and preserves raw for Technical details", () => {
  const other = classifyError("port 5173 is busy", { phase: "preview" })
  expect(other.category).toBe("preview")
  expect(other.what).toBe("The preview did not start.")
  expect(other.why).toBe("The test site could not be launched right now.")
  expect(other.raw).toBe("port 5173 is busy")
  expect(other.canRetry).toBe(true)
})

test("classifyError requires word boundaries for harness names so words like prompt or legacy are not misclassified as AI errors", () => {
  const taken = classifyError("a project called master-prompt-mega-man already belongs to another team; choose another name", {
    status: 409,
    isOperator: true,
  })
  expect(taken.category).toBe("unknown")

  const legacy = classifyError("legacy project slug is reserved", { status: 409, isOperator: true })
  expect(legacy.category).toBe("unknown")

  const noAI = classifyError("Connect agy or omp under Your connections to start a conversation.", { status: 409, isOperator: true })
  expect(noAI.category).toBe("ai-provider")

  const tooLong = classifyError("prompt is too long: 250000 tokens > 200000 maximum", { status: 400, isOperator: true })
  expect(tooLong.category).toBe("ai-provider")
})
