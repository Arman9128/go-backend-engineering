import { invalidID, proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string }>;
};

export async function DELETE(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const { id } = await context.params;
  if (!/^\d+-\d+$/.test(id)) {
    return invalidID("dead letter");
  }
  return proxyGoAPI(request, `/admin/jobs/dead-letters/${id}`, "DELETE");
}
