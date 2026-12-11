import { isID, invalidID, proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string }>;
};

export async function POST(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const { id } = await context.params;
  if (!isID(id)) {
    return invalidID("event");
  }
  return proxyGoAPI(request, `/admin/jobs/outbox/${id}/retry`, "POST");
}
