import { proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string }>;
};

export async function POST(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const { id } = await context.params;
  if (!/^[1-9]\d*$/.test(id)) {
    return Response.json({ error: "Invalid event ID" }, { status: 400 });
  }
  return proxyGoAPI(request, `/admin/jobs/outbox/${id}/retry`, "POST");
}
