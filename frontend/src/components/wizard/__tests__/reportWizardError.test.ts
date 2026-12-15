import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("@sentry/react", () => ({
  captureException: vi.fn(),
}));

import * as Sentry from "@sentry/react";

import { reportWizardError } from "../reportWizardError";

describe("reportWizardError", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    vi.clearAllMocks();
  });

  it("reports the exception once without a duplicate console.error capture", () => {
    const errorSpy = vi.spyOn(console, "error").mockImplementation(() => {});
    const warnSpy = vi.spyOn(console, "warn").mockImplementation(() => {});
    const error = new Error("wizard finish failed");
    const extras = { failures: [{ op: "first-share", detail: "HTTP 403" }] };

    reportWizardError(error, extras);

    expect(Sentry.captureException).toHaveBeenCalledTimes(1);
    expect(Sentry.captureException).toHaveBeenCalledWith(error, {
      contexts: { wizard: extras },
    });
    // ConsoleErrorToSentry forwards console.error to Sentry; the helper must
    // not use it or the same failure is captured twice.
    expect(errorSpy).not.toHaveBeenCalled();
    expect(warnSpy).toHaveBeenCalledTimes(1);
    expect(warnSpy).toHaveBeenCalledWith("wizard finish failed", extras);
  });
});
