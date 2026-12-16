import type { components } from "./openapi";

type Self = components["schemas"]["MemberSelf"];
type Connection = components["schemas"]["MemberConnection"];

const selfConnection: Pick<Self, "connection">[] = [
  {},
  { connection: { management_url: "https://netbird.example.com", support_email: null } },
  {
    connection: {
      management_url: "https://netbird.example.com",
      support_email: "support@example.com",
    },
  },
];

// @ts-expect-error The connection block is never null; absent means the server does not project it yet.
const nullConnection: Pick<Self, "connection"> = { connection: null };

// @ts-expect-error support_email is always present; null means no contact address.
const missingSupport: Connection = { management_url: "https://netbird.example.com" };

// @ts-expect-error The management address is never null.
const nullManagement: Connection = { management_url: null, support_email: null };

void [selfConnection, nullConnection, missingSupport, nullManagement];
