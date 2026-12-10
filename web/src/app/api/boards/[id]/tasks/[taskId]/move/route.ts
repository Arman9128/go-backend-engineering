import { proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string; taskId: string }>;
};

export async function PATCH(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const { id, taskId } = await context.params;

  if (!/^[1-9]\d*$/.test(id)) {
    return Response.json({ error: "Invalid board ID" }, { status: 400 });
  }

  if (!/^[1-9]\d*$/.test(taskId)) {
    return Response.json({ error: "Invalid task ID" }, { status: 400 });
  }

  return proxyGoAPI(
    request,
    `/boards/${id}/tasks/${taskId}/move`,
    "PATCH",
  );
}
