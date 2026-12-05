
# AGENTS.md

# KurbanTrack Backend — AI Agent Instructions

## 1. Project Overview

KurbanTrack is a RESTful API backend for managing qurban animals, meat package estimates, recipient allocations, and distribution coupons.

### Technology Stack
- Language: Go
- HTTP Framework: Fiber
- Database: PostgreSQL
- PostgreSQL Driver: pgx
- Architecture: Clean Architecture, following the course's Module 4 structure
- API Format: JSON
- API Prefix: `/api/v1`

### Project Goals
1. Build a working Animals CRUD feature from request to database.
2. Build a full end-to-end Distribution feature (allocation, redemption, cancellation, region scoping, NIK masking, and audit logging) aligned with the Engineering Roadmap & Micro-Commit Plan v1.0.0 (4 December 2026).
3. Maintain clean, readable, testable, and maintainable Go code.
4. Follow the architecture and technical constraints defined in the course materials.

## 2. Scope and Implementation Priorities

### Fully Implemented
The following functionality must work end-to-end (aligned with Engineering Roadmap & Micro-Commit Plan v1.0.0, 4 December 2026):

- `GET /health`
- `POST /api/v1/auth/register`
- `POST /api/v1/auth/login`
- `POST /api/v1/animals`
- `GET /api/v1/animals`
- `GET /api/v1/animals/:id`
- `PUT /api/v1/animals/:id`
- `DELETE /api/v1/animals/:id`
- `POST /api/v1/distributions`
- `GET /api/v1/distributions`
- `PATCH /api/v1/distributions/:code/redeem`
- `PATCH /api/v1/distributions/:code/cancel`
- Distribution audit log endpoint(s) as defined in the approved roadmap (backed by `distribution_logs`)

Animals CRUD includes:
- Request parsing
- Input validation
- Business rule validation
- Repository operations
- PostgreSQL integration
- Consistent JSON responses
- Appropriate HTTP status codes
- Automated tests

Distribution API full implementation includes:
- Request parsing, input validation, and business rule validation
- Animal status validation (`slaughtered` required during allocation)
- Atomic quota validation and coupon state transitions inside PostgreSQL transactions
- Unique coupon code and unique recipient NIK enforcement
- Region scoping based on `region_rt` from JWT claims
- NIK masking for non-admin roles
- Atomic restoration of `allocated_packages` on cancellation
- Audit trail recording in `distribution_logs` inside the same transaction and exposure via the roadmap's audit log endpoint
- Fail-fast application startup when PostgreSQL connection or ping fails
- Consistent JSON responses, appropriate HTTP status codes, and automated tests

Do not expand the project scope beyond the approved roadmap without approval from the project team and Git Master.

## 3. Mandatory Project Structure

Follow this structure based on the course's Module 4:

```text
kurbantrack-backend/
├── app/
│   ├── model/
│   ├── repository/
│   └── service/
├── config/
│   ├── app.go
│   ├── env.go
│   └── logger.go
├── database/
│   └── postgres.go
├── helper/
│   └── response.go
├── middleware/
├── route/
├── migrations/
├── logs/
├── .agents/
├── .env.example
├── .gitignore
├── go.mod
├── go.sum
├── README.md
└── main.go
```

Do not introduce a different architecture or reorganize the project without explicit approval.

### Package Responsibilities

#### `app/model/`
- Define entity structs.
- Define request and response structs.
- Define JSON tags and data representations.
- Keep models independent from Fiber and database queries.
- Do not put business logic or SQL queries here.

#### `app/repository/`
- Define repository interfaces where appropriate.
- Implement PostgreSQL queries.
- Map database rows into model structs.
- Handle database-related errors.
- Do not import Fiber or use HTTP status codes.
- Do not put business rules here.

#### `app/service/`
- Handle HTTP request parsing through `fiber.Ctx`.
- Coordinate business processes.
- Call repository methods.
- Map application errors to appropriate HTTP responses.
- Keep SQL queries and database connection creation out of this package.
- Write business rules as ordinary Go functions that receive structs and return results.
- Keep pure business rules independent from `fiber.Ctx` so they can be tested without starting a server.

#### `config/`
- Load environment variables.
- Configure Fiber.
- Configure logging.
- Register middleware and routes through application setup.
- Do not put SQL queries or business rules here.

#### `database/`
- Create and manage PostgreSQL connections and connection pools.
- Handle connection lifecycle.
- Do not put entity-specific queries here.

#### `helper/`
- Provide reusable, stateless helper functions.
- Keep helpers independent from repository and service packages.
- Use this package for shared response formatting when appropriate.

#### `middleware/`
- Define Fiber middleware.
- Keep database queries and business rules out of middleware.

#### `route/`
- Register API routes.
- Map URLs and HTTP methods to service methods.
- Do not put business logic, validation decisions, or SQL queries here.

#### `main.go`
- Load configuration.
- Initialize logger and database.
- Fail fast during startup if PostgreSQL connection initialization or database ping fails.
- Initialize repositories and services.
- Assemble and start the application.
- Handle graceful shutdown.
- Do not put HTTP request processing, SQL queries, or business rules here.

## 4. Architecture Rules

The project must follow these dependency boundaries:

- `model` must not depend on other application packages.
- `repository` may depend on `model`.
- `service` may depend on `model` and `repository`.
- `route` maps requests to service methods.
- `config` assembles the application.
- `main.go` initializes and connects dependencies.

Important restrictions:

- Never create packages, folders, files, or structs named `controller` or `handler`.
- Do not introduce `domain`, `usecase`, or `delivery` layers from another architecture template.
- Do not move the course's `app/service` responsibilities into a different package.
- Do not import Fiber inside `app/repository`.
- Do not execute SQL queries inside `app/service`.
- Do not put business logic inside `route`.
- Do not put business logic inside `main.go`.
- Avoid circular package dependencies.

Before adding a new package, explain why the existing structure cannot accommodate the requirement.

## 5. Business Rules

### Animal Rules
- Animal code must be unique.
- Supported animal species: `sapi`, `kambing`, and `domba`.
- Animal weight must be greater than zero.
- Estimated package quantity must be greater than zero.
- Allocated package quantity must not exceed estimated package quantity.
- An animal must not be deleted while it still has active allocations.
- Invalid input must return a meaningful error response.

### Distribution Rules
The following rules are mandatory for the full Distribution API implementation:

- Animal status must be `slaughtered` when allocating a distribution coupon.
- Quota validation (`allocated_packages < estimated_packages`) must be performed atomically within a database transaction.
- Recipient NIK must be unique.
- Coupon code must be unique.
- Region scoping must be enforced based on `region_rt` from the authenticated user's JWT claims.
- Recipient NIK must be masked in API responses for non-admin roles.
- A coupon can only be redeemed when its status is `allocated`.
- A coupon can only be cancelled when its status is `allocated`, and cancellation must atomically restore (decrement) `allocated_packages` on the corresponding animal without allowing negative counts.
- Allocation must never exceed the animal's estimated package quota.
- Every status change must be recorded in `distribution_logs` within the same database transaction.
- Implement the distribution audit log endpoint according to the approved roadmap.

## 6. Database Rules

- Use PostgreSQL with pgx.
- Keep SQL queries inside repository implementations.
- Use parameterized SQL queries.
- Never concatenate user input directly into SQL statements.
- Use database constraints for data integrity where appropriate.
- Use migrations to manage schema changes.
- Do not commit database credentials or local environment files.
- Handle database errors explicitly.
- Application startup must fail fast if PostgreSQL connection creation or ping fails.
- Use transactions when multiple database operations must succeed or fail together.

For distribution transactions:
- Validate that animal status is `slaughtered` and quota is available atomically inside the allocation transaction (`SELECT ... FOR UPDATE`).
- Prevent concurrent allocations from exceeding animal quotas.
- Prevent concurrent redemption or cancellation of the same coupon (`SELECT ... FOR UPDATE`).
- Use atomic conditional updates or transactions for these operations, including atomically restoring `allocated_packages` on cancellation (`allocated_packages > 0`).
- Record distribution status changes in `distribution_logs` in the same transaction as the status update.

## 7. Go Coding Standards

- Follow idiomatic Go conventions.
- Use meaningful package, function, method, and variable names.
- Keep functions focused and reasonably small.
- Handle errors explicitly; do not silently ignore errors.
- Avoid unnecessary global variables.
- Avoid unnecessary abstractions and dependencies.
- Use `context.Context` for database operations where appropriate.
- Use dependency injection instead of creating database connections inside services.
- Format all Go files using `gofmt`.
- Keep exported identifiers documented when appropriate.
- Do not use `panic` for ordinary application errors.

Before adding a dependency:
1. Check whether the standard library or existing dependencies are sufficient.
2. Explain why the new dependency is needed.
3. Avoid adding packages that are unnecessary for the current assignment.

## 8. API and Response Standards

- Use JSON for request and response bodies.
- Use consistent response structures.
- Use appropriate HTTP status codes.
- Validate request data before calling repository operations.
- Return meaningful error messages without exposing internal database details.
- Handle invalid IDs, missing records, duplicate values, and database failures.

Do not change an existing API contract without explaining the impact.

## 9. Testing and Quality Assurance

Before considering a task complete, run the relevant checks:

```bash
gofmt -w .
go test ./...
go build ./...
```

For database-related changes:
- Verify that migrations can be applied.
- Test repository operations against PostgreSQL when possible.
- Verify both successful and failure scenarios.

For Animals CRUD, test at least:
- Successful create, list, detail, update, and delete.
- Invalid animal species.
- Zero or negative weight.
- Zero or negative estimated packages.
- Duplicate animal code.
- Non-existent animal ID.
- Attempt to delete an animal that still has allocations.

For Distribution API, test at least:
- Allocation rejected when animal status is not `slaughtered`.
- Atomic quota enforcement (including quota exhausted and concurrent allocation protection).
- Duplicate coupon code and duplicate recipient NIK rejection.
- Region scoping enforcement based on JWT `region_rt`.
- NIK masking for non-admin roles.
- Redeem allowed only on `allocated` status (rejected on `redeemed` or `cancelled`).
- Cancel allowed only on `allocated` status and atomically restoring `allocated_packages`.
- Audit log creation in `distribution_logs` within the same transaction and audit log endpoint retrieval.

Never claim that tests pass unless they have actually been executed.

If a test cannot be executed, state the reason clearly.

## 10. Environment and Security

- Never commit `.env`.
- Only commit `.env.example`.
- Add `logs/` and generated binaries to `.gitignore`.
- Never hardcode database credentials, secrets, or tokens.
- Never expose `JWT_SECRET` in code, logs, or API responses.
- Never allow public self-registration to register as `admin` (enforce least-privilege default role on public registration).
- Always use parameterized SQL queries and never concatenate user input directly into SQL statements.
- Never expose full recipient NIK values to non-admin roles (enforce NIK masking).
- Do not expose sensitive information in logs or API responses.
- Keep environment variable names consistent across the project.

## 11. Git Workflow

The project uses a branch-based workflow.

Rules:
- Never push directly to `main`.
- Every member, including Git Master, must work on a separate branch.
- Use Pull Requests to merge changes into `main`.
- Git Master is responsible for reviewing and merging PRs.
- Always use **Create a merge commit** when merging PRs.
- Do not use Squash and Merge or Rebase and Merge.
- Follow **Conventional Commits** format for commit messages.
- Prefer small, focused micro-commits for each logical change.
- Never use force push (`git push --force`) or `git reset --hard`.
- Do not commit unrelated changes together.
- Do not overwrite another member's work.

Suggested branch naming:

- `feat/animal-model`
- `feat/animal-repository`
- `feat/animal-service`
- `feat/animal-route`
- `feat/database-migration`
- `feat/distribution-service`
- `feat/distribution-audit-log`
- `docs/project-documentation`
- `fix/bug-description`

Suggested commit format:

```text
feat(animal): add animal creation
fix(repository): handle missing animal record
test(animal): add validation tests
docs(readme): update local setup instructions
chore(config): add environment example
```

Before preparing a PR:
1. Ensure the branch is based on the latest `main`.
2. Run formatting, tests, and build checks.
3. Review the diff for unrelated changes.
4. Explain the implementation and testing results in the PR description.

## 12. AI Agent Working Rules

Before modifying code:

1. Inspect the existing project structure.
2. Read relevant source files.
3. Understand existing interfaces and dependencies.
4. Identify which package should own the change.
5. Explain the proposed approach briefly when the change affects architecture or multiple packages.

While modifying code:

- Follow existing project conventions.
- Make the smallest reasonable change.
- Do not rewrite unrelated files.
- Do not silently change API contracts or database schemas.
- Do not create duplicate implementations.
- Do not assume a feature is implemented just because its route exists.

After modifying code:

1. Summarize files created or modified.
2. Explain important implementation decisions.
3. Report commands and tests actually executed.
4. Report any remaining issues or limitations.
5. Mention any migration or configuration steps required.

If a requirement is ambiguous or conflicts with these instructions, do not guess. Explain the conflict and ask for clarification.

## 13. Priority of Instructions

When working on this project, follow this priority:

1. Explicit instructions from the user (and Git Master) for the current task.
2. Approved Engineering Roadmap & Micro-Commit Plan v1.0.0 (4 December 2026) for the 5–9 December 2026 development target.
3. Course Module 4 architecture and folder responsibilities.
4. This `AGENTS.md`.
5. Initial SRS document (retained as a baseline reference only; must not be used to override or invalidate newly approved roadmap requirements).
6. Existing code conventions.

Do not silently resolve conflicts by introducing a different architecture. Explain the conflict first.
