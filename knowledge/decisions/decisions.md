# Design decisions

Parent: [Knowledge base](../README.md).

Decision records explain why the group selected an approach. They do not replace
official assignment requirements or general concept notes.

1. [0001: Collaboration framework](0001-collaboration-framework.md): Markdown,
   a shared knowledge index, and a human/agent-editable backlog.
2. [0002: Lab 1 server and locking](0002-lab1-server-and-locking.md): ordered
   routing, middleware, caller-owned validation, and generic keyed locking.
3. [0003: Shared server and Lab 1 packages](0003-shared-server-and-lab1-packages.md):
   the reusable `httpserver` module, application adapters, middleware, and file policy.
4. [0004: Lab 1 source and docs](0004-lab1-source-and-docs.md): `src/` and `docs/`
   folders, stable module/agent-guide placement, and updated build commands.
5. [0005: Pub-sub and waiting admission](0005-pubsub-and-waiting-admission.md):
   withdrawn implementation; retained as historical context.
6. [0006: Explicit request slots](0006-explicit-request-slots.md): a visible
   admission experiment, withdrawn with the bonus reset.
7. [0007: Return to the basic server](0007-return-to-basic-server.md): restored
   the pre-bonus server, then added the approved one-package broker using the
   ordinary handler limit.
8. [0008: Lab 3 services](0008-lab3-services.md) records how Chord and Files
   share a listener and coordinate placement decisions.

Use the next available number for a significant new decision. State whether it
is proposed or accepted, its context, alternatives, and consequences. Mark a
decision superseded when a later accepted choice replaces it.
