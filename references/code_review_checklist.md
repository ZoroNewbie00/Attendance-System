# Code review checklist

This checklist covers common review items for TypeScript, JavaScript, Python, Swift, Kotlin, and Go.

- Correctness: Does the code do what it intends to do? Are edge cases handled?
- Tests: Are there unit/integration tests covering new behavior? Are they meaningful?
- Style: Is style consistent with the project's conventions and linters?
- Performance: Are there obvious inefficiencies or N+1 patterns?
- Security: Input validation, authentication, authorization, and secrets handling.
- Error handling: Clear error messages and proper propagation.
- Dependencies: Any new dependencies, and are they necessary/trusted?
- Documentation: Public APIs, README updates, and inline explanations where needed.
- Maintainability: Clear naming, separation of concerns, and reasonable function sizes.
- Backwards compatibility: Does the change preserve existing contracts?
