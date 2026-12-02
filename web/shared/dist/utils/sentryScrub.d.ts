/**
 * Sentry event scrubber. Redacts PII and biometric data before transmission.
 *
 * Used by both the backend API (`backend/src/instrument.ts`) and the engine
 * (`engine/src/instrument.ts`). Both surfaces process biometric and identity
 * data; an unscrubbed Sentry event from either is a GDPR Article 9 incident.
 *
 * Operates on plain JS objects — no Sentry SDK types imported, so this module
 * has zero runtime dependency on @sentry/node.
 */
/** Field names whose values are redacted regardless of where they appear. Compared case-insensitively. */
export declare const PII_FIELDS: ReadonlySet<string>;
/**
 * Apply free-text PII patterns to a string. Returns the redacted string.
 * Safe for primitives — non-string input is returned unchanged.
 */
export declare function scrubText(value: unknown): unknown;
/**
 * Recursively redact PII field values in any object/array. Mutates in place.
 * Uses a WeakSet to short-circuit on circular references — Sentry event
 * payloads contain them (event.contexts.os ↔ event.contexts.runtime).
 */
export declare function redactPII(obj: any, seen?: WeakSet<object>): any;
/**
 * Scrub a Sentry event payload before transmission. Removes:
 *  - request body / query string / cookies
 *  - sensitive headers (case-insensitive)
 *  - PII field values anywhere in extra/contexts/breadcrumbs/tags/user
 *  - free-text PII patterns from event.message, exception values, breadcrumb messages
 *  - stack-frame local variables (defense-in-depth against sendDefaultPii regression)
 *
 * Returns the scrubbed event, or a minimal stub if scrubbing throws — never
 * the original event with PII intact.
 */
export declare function scrubSentryEvent(event: any): any;
