"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { AlertOctagon, Boxes, Network, Rocket, Route } from "lucide-react";
import { cn } from "@/lib/utils";

const ITEMS = [
  { href: "/apm/services", label: "Services", icon: Boxes },
  { href: "/apm/traces", label: "Traces", icon: Route },
  { href: "/apm/service-map", label: "Service Map", icon: Network },
  { href: "/apm/exceptions", label: "Exceptions", icon: AlertOctagon },
  { href: "/apm/setup", label: "Setup", icon: Rocket },
];

/** Sub-navigation shared by every APM page. */
export function APMNav() {
  const path = usePathname();
  return (
    <nav className="mb-5 flex gap-0.5 overflow-x-auto border-b" aria-label="APM">
      {ITEMS.map(({ href, label, icon: Icon }) => {
        const active = path === href || path.startsWith(`${href}/`);
        return (
          <Link
            key={href}
            href={href}
            className={cn(
              "relative -mb-px flex shrink-0 items-center gap-1.5 border-b-2 px-3 py-2.5 text-[13px] transition-colors",
              active ? "border-primary font-medium text-foreground" : "border-transparent text-muted-foreground hover:text-foreground",
            )}
          >
            <Icon className="h-3.5 w-3.5" />
            {label}
          </Link>
        );
      })}
    </nav>
  );
}
