import { proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string }>;
};

export async function POST(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const { id } = await context.params;
  if (!/^\d+-\d+$/.test(id)) {
    return Response.json({ error: "Invalid dead letter ID" }, { status: 400 });
  }
  return proxyGoAPI(request, `/admin/jobs/dead-letters/${id}/replay`, "POST");
}
