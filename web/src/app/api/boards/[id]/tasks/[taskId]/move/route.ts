import { isID, invalidID, proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string; taskId: string }>;
};

export async function PATCH(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const { id, taskId } = await context.params;

  if (!isID(id)) {
    return invalidID("board");
  }

  if (!isID(taskId)) {
    return invalidID("task");
  }

  return proxyGoAPI(
    request,
    `/boards/${id}/tasks/${taskId}/move`,
    "PATCH",
  );
}
