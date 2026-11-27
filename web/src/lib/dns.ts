export const DNS_RECORD_TYPES = [
  "A",
  "AAAA",
  "CNAME",
  "TXT",
  "SRV",
  "MX",
  "PTR",
  "CAA",
  "NS",
] as const;

export type DNSRecordTypeValue = (typeof DNS_RECORD_TYPES)[number];

export const DNS_RECORD_TYPE_OPTIONS: { value: DNSRecordTypeValue; label: string }[] = [
  { value: "A", label: "A (IPv4)" },
  { value: "AAAA", label: "AAAA (IPv6)" },
  { value: "CNAME", label: "CNAME (Alias)" },
  { value: "TXT", label: "TXT (Text)" },
  { value: "SRV", label: "SRV (Service)" },
  { value: "MX", label: "MX (Mail)" },
  { value: "PTR", label: "PTR (Pointer)" },
  { value: "CAA", label: "CAA (Cert Authority)" },
  { value: "NS", label: "NS (Nameserver)" },
];

export function supportsDynamicIPLink(recordType: string): boolean {
  return recordType === "A" || recordType === "AAAA";
}

export function isIPv6Address(address: string): boolean {
  return address.includes(":");
}

export function matchesRecordIPFamily(recordType: string, address: string): boolean {
  if (!address) {
    return false;
  }
  if (recordType === "A") {
    return !isIPv6Address(address);
  }
  if (recordType === "AAAA") {
    return isIPv6Address(address);
  }
  return false;
}

export function formatTTL(seconds: number): string {
  if (seconds >= 86400 && seconds % 86400 === 0) {
    return `${seconds / 86400}d`;
  }
  if (seconds >= 3600 && seconds % 3600 === 0) {
    return `${seconds / 3600}h`;
  }
  if (seconds >= 60 && seconds % 60 === 0) {
    return `${seconds / 60}m`;
  }
  return `${seconds}s`;
}

export function placeholderForRecordType(recordType: DNSRecordTypeValue): string {
  switch (recordType) {
    case "A":
      return "10.0.10.10";
    case "AAAA":
      return "fd00:10::10";
    case "CNAME":
      return "target.homelab.local";
    case "TXT":
      return "v=spf1 -all";
    case "SRV":
      return "10 5 8080 app.homelab.local";
    case "MX":
      return "10 mail.homelab.local";
    case "PTR":
      return "pve-01.homelab.local";
    case "CAA":
      return "0 issue letsencrypt.org";
    case "NS":
      return "ns1.homelab.local";
  }
}
