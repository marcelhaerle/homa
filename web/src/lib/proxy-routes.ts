export const PROXY_TLS_MODES = ["auto", "internal", "off", "custom"] as const;

export type ProxyTLSModeValue = (typeof PROXY_TLS_MODES)[number];

export const PROXY_TLS_MODE_OPTIONS: {
  value: ProxyTLSModeValue;
  label: string;
  description: string;
}[] = [
  { value: "auto", label: "Auto (ACME)", description: "Automatic Let's Encrypt / ZeroSSL TLS" },
  { value: "internal", label: "Internal CA", description: "Caddy local internal CA certificate" },
  { value: "off", label: "Off (HTTP)", description: "Plain HTTP without TLS termination" },
  {
    value: "custom",
    label: "Custom",
    description: "Custom TLS directives supplied in snippet",
  },
];

export function formatTLSMode(mode: string): string {
  switch (mode) {
    case "auto":
      return "Auto";
    case "internal":
      return "Internal";
    case "off":
      return "Off";
    case "custom":
      return "Custom";
    default:
      return mode;
  }
}
