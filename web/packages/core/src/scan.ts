// Scanning is a task per library (kind "scan:<id>"). Run now is a persisted
// request the scheduler picks up within seconds, even while tasks are paused.
import { ok, type Api, type Schemas } from "./api";

export async function runNow(api: Api, task: Schemas["Task"]) {
  await ok(api.POST("/tasks/{taskId}/runs", { params: { path: { taskId: task.id } } }));
}
