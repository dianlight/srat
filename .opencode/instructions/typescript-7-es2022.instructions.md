<!-- DOCTOC SKIP -->

---

description: 'Guidelines for TypeScript Development targeting TypeScript 7.0+ and ES2022 output'
applyTo: '**/\*.ts,**/\*.tsx'

---

# TypeScript Development

> These instructions assume projects are built with TypeScript 7.0 (Go-based `tsc` compiler from the official `typescript` package) compiling to an ES2022 JavaScript baseline. The project uses `typescript` whose `tsc` binary is the TypeScript 7.0 (Go-based) compiler.

## TypeScript Version and Tooling

- **TypeScript Version**: 7.0 stable (Go-based `tsc` compiler)
- **Target**: ES2022 with modern ECMAScript features
- **Type Checking**: Uses `bun check` command (Bun 1.5 built-in, port of typescript-go; ~3.7x faster than `tsc`)
- **Migration Guide**: See `frontend/TYPESCRIPT_MIGRATION.md` for upgrade details
- **Release**: TypeScript 7.0 - [Official Announcement](https://devblogs.microsoft.com/typescript/announcing-typescript-7-0/)

### TypeScript 7.0 Key Changes

**Removed Features** (No longer supported - do not use):
- ❌ `experimentalDecorators` - Use native decorators instead
- ❌ `useDefineForClassFields: false` - ES2022+ requires default `true`
- ❌ `target: es5` - ES2015+ is the minimum
- ❌ Classic module resolution - Use `bundler` or `node`
- ❌ AMD/UMD module emit - ESM and CommonJS only
- ❌ `baseUrl` - Removed in TS 7.0, use path mappings without it
- ❌ `outFile` - No longer supported
- ❌ `--downlevelIteration` - No longer needed with ES2015+
- ❌ Import assertion syntax (`import ... assert { ... }`) - Use import attributes (`import ... with { ... }`)

**Enabled by Default** (was opt-in in TS 6.0):
- ✅ `esModuleInterop: true` - Now the default in TS 7.0
- ✅ `noUncheckedSideEffectImports: true` - Carried forward from TS 6.0

**Strict Flags** (keep enabled):
- ✅ `noImplicitOverride: true` - Requires explicit `override` keyword on class methods
- ✅ `strict: true` - Default for all projects
- 🚧 `noUncheckedIndexedAccess: true` - TODO: See migration guide for implementation plan

**Performance Benefits**:
- 7-10x faster cold builds with native (Go) compiler
- Multi-threaded type-checking by default
- Smarter incremental builds with improved caching
- Reduced memory usage compared to JavaScript-based compiler

## Core Intent

- Respect the existing architecture and coding standards.
- Prefer readable, explicit solutions over clever shortcuts.
- Extend current abstractions before inventing new ones.
- Prioritize maintainability and clarity, short methods and classes, clean code.

## General Guardrails

- Target TypeScript 7.0+ / ES2022 and prefer native features over polyfills.
- Use pure ES modules; never emit `require`, `module.exports`, or CommonJS helpers.
- Rely on the project's build, lint, and test scripts unless asked otherwise.
- Note design trade-offs when intent is not obvious.
- Follow the TypeScript 7.0 migration guide when making config changes.

## Project Organization

- Follow the repository's folder and responsibility layout for new code.
- Use kebab-case filenames (e.g., `user-session.ts`, `data-service.ts`) unless told otherwise.
- Keep tests, types, and helpers near their implementation when it aids discovery.
- Reuse or extend shared utilities before adding new ones.

## Naming & Style

- Use PascalCase for classes, interfaces, enums, and type aliases; camelCase for everything else.
- Skip interface prefixes like `I`; rely on descriptive names.
- Name things for their behavior or domain meaning, not implementation.

## Formatting & Style

- Run the repository's lint/format scripts (e.g., `npm run lint`) before submitting.
- Match the project's indentation, quote style, and trailing comma rules.
- Keep functions focused; extract helpers when logic branches grow.
- Favor immutable data and pure functions when practical.

## Type System Expectations

- Avoid `any` (implicit or explicit); prefer `unknown` plus narrowing.
- Use discriminated unions for realtime events and state machines.
- Centralize shared contracts instead of duplicating shapes.
- Express intent with TypeScript utility types (e.g., `Readonly`, `Partial`, `Record`).
- With `noImplicitOverride` enabled, use `override` keyword for methods that override parent class methods.
- **`tsc` (Go-based) enforces `import type` for type-only positions.** Any symbol from an import that is only used in a type position (e.g. `mode: Telemetry_mode`) **must** be declared with `import type { Telemetry_mode }`. Plain `import` is rejected by the strict `import type` checking. This applies to all generated enums and types from `sratApi` (e.g. `Telemetry_mode`, `Usage`, `Type`). Guard to use: always run `bun tsc --noEmit` on every file in a changed module, not only the directly edited file.

## Class Inheritance and Override Keyword

With `noImplicitOverride: true` enabled, you **must** use the `override` keyword when overriding methods from a parent class:

```typescript
export class MyComponent extends Component<Props, State> {
  // ✅ CORRECT - override keyword required
  public override componentDidMount() {
    // ...
  }

  public override render() {
    return <div>...</div>;
  }

  // ❌ INCORRECT - missing override keyword
  // public componentDidMount() { ... }
}
```

## Async, Events & Error Handling

- Use `async/await`; wrap awaits in try/catch with structured errors.
- Guard edge cases early to avoid deep nesting.
- Send errors through the project's logging/telemetry utilities.
- Surface user-facing errors via the repository's notification pattern.
- Debounce configuration-driven updates and dispose resources deterministically.

## Architecture & Patterns

- Follow the repository's dependency injection or composition pattern; keep modules single-purpose.
- Observe existing initialization and disposal sequences when wiring into lifecycles.
- Keep transport, domain, and presentation layers decoupled with clear interfaces.
- Supply lifecycle hooks (e.g., `initialize`, `dispose`) and targeted tests when adding services.

## External Integrations

- Instantiate clients outside hot paths and inject them for testability.
- Never hardcode secrets; load them from secure sources.
- Apply retries, backoff, and cancellation to network or IO calls.
- Normalize external responses and map errors to domain shapes.

## Security Practices

- Validate and sanitize external input with schema validators or type guards.
- Avoid dynamic code execution and untrusted template rendering.
- Encode untrusted content before rendering HTML; use framework escaping or trusted types.
- Use parameterized queries or prepared statements to block injection.
- Keep secrets in secure storage, rotate them regularly, and request least-privilege scopes.
- Favor immutable flows and defensive copies for sensitive data.
- Use vetted crypto libraries only.
- Patch dependencies promptly and monitor advisories.

## Configuration & Secrets

- Reach configuration through shared helpers and validate with schemas or dedicated validators.
- Handle secrets via the project's secure storage; guard `undefined` and error states.
- Document new configuration keys and update related tests.

## UI & UX Components

- Sanitize user or external content before rendering.
- Keep UI layers thin; push heavy logic to services or state managers.
- Use messaging or events to decouple UI from business logic.

## Testing Expectations

- Add or update unit tests with the project's framework and naming style.
- Expand integration or end-to-end suites when behavior crosses modules or platform APIs.
- Run targeted test scripts for quick feedback before submitting.
- Avoid brittle timing assertions; prefer fake timers or injected clocks.
- Tests must follow patterns in `frontend/__tests__` directories.

## Performance & Reliability

- Lazy-load heavy dependencies and dispose them when done.
- Defer expensive work until users need it.
- Batch or debounce high-frequency events to reduce thrash.
- Track resource lifetimes to prevent leaks.

## Documentation & Comments

- Add JSDoc to public APIs; include `@remarks` or `@example` when helpful.
- Write comments that capture intent, and remove stale notes during refactors.
- Update architecture or design docs when introducing significant patterns.

## TypeScript Configuration Best Practices

When modifying `tsconfig.json`:

1. **Do not re-introduce removed features**:
   - No `experimentalDecorators`
   - No `useDefineForClassFields: false`
   - No `target: es5` or older
   - No classic module resolution
   - No `baseUrl`
   - No `outFile`

2. **Maintain strict type checking**:
   - Keep `strict: true`
   - Keep `noImplicitOverride: true`
   - Consider enabling `noUncheckedIndexedAccess` after reviewing migration guide

3. **Performance optimizations**:
   - Keep `types` limited to an explicit allowlist (e.g. `["bun", "react", "react-dom"]`, not `[]`) for faster builds
   - Use `incremental: true` for caching
   - Target ES2022 or newer for modern features

4. **Reference the migration guide**:
   - See `frontend/TYPESCRIPT_MIGRATION.md` for detailed upgrade information
   - Check TODO items before enabling additional strict flags

## Common Patterns for TypeScript 7.0+

### Using Native Decorators (Not Experimental)

```typescript
// ✅ CORRECT - Native decorators (TypeScript 7.0+)
function logged(target: any, context: ClassMethodDecoratorContext) {
  return function(...args: any[]) {
    console.log(`Calling ${String(context.name)}`);
    return target.apply(this, args);
  };
}

class MyClass {
  @logged
  myMethod() { }
}
```

### Class Field Initialization (ES2022+ Semantics)

```typescript
// ✅ CORRECT - Class fields with ES2022+ semantics
class MyComponent {
  // Field initializers run after super() call
  public state = { count: 0 };

  constructor() {
    // super() called first (if extending)
    // then field initializers run
    // then constructor body runs
  }
}
```

## TypeScript 7.0 Code Optimization Patterns

### Leveraging Improved Type Inference

**Avoid Unnecessary Type Assertions:**
```typescript
// ❌ Before - unnecessary cast
const diskInfo = (diskHealth as any)?.per_disk_info?.[key];

// ✅ After (TS 7.0) - properly typed
const diskInfo = diskHealth?.per_disk_info?.[key]; // Type correctly inferred
```

**Simplify Type Guards:**
```typescript
// ❌ Before - redundant casts after guard
const h = headers as Record<string, string>;
const v = h[key] ?? (h as Record<string, string>)[key.toLowerCase()];

// ✅ After (TS 7.0) - single cast, improved control flow
const h = headers as Record<string, string>;
const v = h[key] ?? h[key.toLowerCase()]; // Type properly narrowed
```

**Use Const Type Parameters:**
```typescript
// ✅ Better generic type specificity
function getProperty<K extends string>(
  obj: Record<K, unknown>,
  key: K
) {
  return obj[key]; // More precise inference
}
```

**Leverage HMR Type Support:**
```typescript
// ❌ Before - unsafe any cast
if (import.meta && (import.meta as any).hot) {
  (import.meta as any).hot.accept(() => reload());
}

// ✅ After (TS 7.0) - native support
if (import.meta.hot) {
  import.meta.hot.accept(() => reload());
}
```

**Avoid Deprecated Import Assertions:**
```typescript
// ❌ Deprecated (removed in TS 7.0)
import data from './data.json' assert { type: 'json' };
const module = await import('./module.js', { assert: { type: 'module' } });

// ✅ Use import attributes instead
import data from './data.json' with { type: 'json' };
```

### Indexed Access Safety (Planned Enhancement)

When `noUncheckedIndexedAccess` is enabled:

```typescript
const items = ['a', 'b', 'c'];
const item = items[0]; // Type: string | undefined

// Use optional chaining or null checks
const length = items[0]?.length;
const value = items[0] ?? 'default';

// Or explicit type guards
if (items[0] !== undefined) {
  const definiteValue = items[0]; // Type: string
}
```

## Migration Status (TypeScript 7.0)

This section consolidates status from `docs/TYPESCRIPT_7_IMPLEMENTATION_SUMMARY.md` and `docs/TYPESCRIPT_7_DOCUMENTATION_UPDATE_SUMMARY.md`.

### What Was Changed

- **`frontend/tsconfig.json`**: Version references updated to TS 7.0; deprecated-flags and `esModuleInterop` comments reflect TS 7.0 removals/defaults.
- **`frontend/package.json`**: Peer dependency `"typescript": "^7.0.2"` (stable Go-based `tsc`); `tsgo`/native-preview tooling removed.
- **Tooling (`root .mise.toml`, `frontend/.mise.toml`)**: Upgraded to stable `typescript@7.0.2`; all `tsgo --noEmit` invocations replaced with `bun tsc --noEmit`.
- **Documentation**: This instruction file, `frontend/TYPESCRIPT_MIGRATION.md`, and the two summary docs below were migrated to TypeScript 7.0.

### Current Status

✅ **TypeScript 7.0 Stable**: Config, tooling, and documentation migrated. Verified green:
- `bun tsc --noEmit` (plain) — clean
- `mise run //frontend:lint` — passes
- `mise run //frontend:build ../backend/src/web/static --version 0.0.0` — production `tsc` + bundle
- `bun x vitest run` — 92 test files / 684 tests passing

🚧 **Code Refactoring**: `noUncheckedIndexedAccess` still disabled pending refactoring of ~6 files (~13 indexed-access locations). Documented in `frontend/TYPESCRIPT_MIGRATION.md`.

### Verification Commands

```bash
cd frontend

# Type check
bun tsc --noEmit

# Run tests (Bun 1.4 runtime — ~35-50% faster; do NOT add --coverage here)
bun --bun x vitest run

# Production build
bun run build

# Linting
bun run lint
```

### Forbidden Flags (Never Re-Introduce)

- ❌ `experimentalDecorators` — use native decorators
- ❌ `useDefineForClassFields: false` — ES2022+ requires `true`
- ❌ `target: es5` or older — minimum ES2022
- ❌ Classic module resolution — use `bundler` or `node`
- ❌ `baseUrl` / `outFile` — removed in TS 7.0

### Required Patterns

- ✅ Use `override` keyword for class method overrides
- ✅ Target ES2022 or newer
- ✅ Use `bun tsc --noEmit` for type checking
- ✅ Keep `types` limited to an explicit allowlist for faster builds

## Migration Resources

- **Migration Guide**: `frontend/TYPESCRIPT_MIGRATION.md`
- **Implementation Summary**: `docs/TYPESCRIPT_7_IMPLEMENTATION_SUMMARY.md`
- **Documentation Update Summary**: `docs/TYPESCRIPT_7_DOCUMENTATION_UPDATE_SUMMARY.md`
- **Official Release Notes**: [TypeScript 7.0](https://devblogs.microsoft.com/typescript/announcing-typescript-7-0/)
- **TypeScript 7.0 (Go-based) Discussion**: [microsoft/typescript-go](https://github.com/microsoft/typescript-go/discussions/825)
