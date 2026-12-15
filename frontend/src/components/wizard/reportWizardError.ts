import * as Sentry from "@sentry/react";

/**
 * Report a wizard failure to Sentry exactly once.
 *
 * `console.error` is deliberately avoided: `ConsoleErrorToSentry` forwards
 * every `console.error` to Sentry, which double-reported wizard failures
 * (SRAT-FRONTEND-39 / SRAT-FRONTEND-3A). `console.warn` keeps the failure
 * visible in the browser console without triggering the duplicate capture.
 */
export const reportWizardError = (
  error: Error,
  contexts: Record<string, unknown>,
): void => {
  console.warn(error.message, contexts);
  Sentry.captureException(error, { contexts: { wizard: contexts } });
};
