import type { components } from "./openapi";

type Self = components["schemas"]["MemberSelf"];
type Options = components["schemas"]["MemberCheckoutOptions"];
type Plan = components["schemas"]["OfferedPlan"];

const selfCheckout: Pick<Self, "checkout">[] = [
  {},
  {
    checkout: {
      plans: [],
      return_urls: ["https://portal.example.com/member/billing"],
    },
  },
  {
    checkout: {
      plans: [
        {
          plan_id: "b4fe029a-ecbf-4b1a-9ee7-de399791ae6e",
          code: "standard",
          display_name: { "zh-TW": "標準方案", en: "Standard" },
          device_limit: 3,
          price: { amount_minor: 15000, currency: "TWD", billing_interval: "month" },
        },
      ],
      return_urls: ["https://portal.example.com/member/billing"],
    },
  },
];

// @ts-expect-error The checkout block is never null; absent means the server does not project it yet.
const nullCheckout: Pick<Self, "checkout"> = { checkout: null };

const intervals: Plan["price"]["billing_interval"][] = ["month", "year"];
// @ts-expect-error Only month and year are valid billing intervals.
const badInterval: Plan["price"]["billing_interval"] = "week";

const noProviderRef: Plan = {
  plan_id: "b4fe029a-ecbf-4b1a-9ee7-de399791ae6e",
  code: "standard",
  display_name: { "zh-TW": "標準方案" },
  device_limit: 3,
  price: {
    amount_minor: 15000,
    currency: "TWD",
    billing_interval: "month",
    // @ts-expect-error Members never see the provider price reference.
    provider_price_ref: "price_example",
  },
};

// @ts-expect-error Both plans and return_urls are required.
const missingURLs: Options = { plans: [] };

void [selfCheckout, nullCheckout, intervals, badInterval, noProviderRef, missingURLs];
