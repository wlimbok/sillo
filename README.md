# Sillo

[中文](README.zh-CN.md)

Sillo is a graph runtime for Go applications, designed for building stateful agents and workflows. It organizes ordinary code and model calls into composable execution graphs, with concurrent scheduling, task retries, run suspension and resumption, and checkpoint persistence. The caller supplies the model.

## Core

- **Composable execution graphs**: combine ordinary Go code, model calls, tools, and control flow in one graph executed by the runtime.
- **Concurrent scheduling**: run concurrent tasks and independent frames while explicitly managing synchronous waits and asynchronous lifecycles.
- **Suspend, resume, and retry**: pause a run, continue it later, and retry failed tasks according to policy.
- **Checkpoint persistence**: save runtime state and resume from a checkpoint after interruption.
- **Subgraph runs**: nested graphs have isolated runtimes and RunIds; retained child runs can be inspected and receive messages by RunId.
