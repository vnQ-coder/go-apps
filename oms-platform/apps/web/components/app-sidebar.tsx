"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import {
  Boxes,
  LayoutGrid,
  PlusCircle,
  ShoppingBag,
  Store,
  type LucideIcon,
} from "lucide-react";

import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarRail,
} from "@/components/ui/sidebar";

const items: { href: string; label: string; icon: LucideIcon }[] = [
  { href: "/", label: "Overview", icon: LayoutGrid },
  { href: "/orders", label: "Orders", icon: ShoppingBag },
  { href: "/orders/new", label: "Create order", icon: PlusCircle },
  { href: "/inventory", label: "Inventory", icon: Boxes },
];

// AppSidebar is the official shadcn Sidebar: collapsible to an icon rail,
// keyboard-shortcut + rail toggle, tooltips when collapsed. Styled with our
// Shopify-tinted sidebar tokens; the brand mark uses the Shopify green.
export function AppSidebar() {
  const pathname = usePathname();

  const isActive = (href: string) =>
    href === "/orders"
      ? pathname === "/orders" ||
        (pathname.startsWith("/orders/") && pathname !== "/orders/new")
      : pathname === href;

  return (
    <Sidebar collapsible="icon">
      <SidebarHeader>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton
              size="lg"
              tooltip="OMS Console"
              render={<Link href="/" />}
            >
              <span className="flex aspect-square size-8 items-center justify-center rounded-md bg-brand text-brand-foreground">
                <Store className="size-4" />
              </span>
              <span className="grid flex-1 text-left leading-tight">
                <span className="truncate text-sm font-semibold">
                  OMS Console
                </span>
                <span className="truncate text-xs text-muted-foreground">
                  Operations
                </span>
              </span>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarHeader>

      <SidebarContent>
        <SidebarGroup>
          <SidebarGroupLabel>Operations</SidebarGroupLabel>
          <SidebarMenu>
            {items.map(({ href, label, icon: Icon }) => (
              <SidebarMenuItem key={href}>
                <SidebarMenuButton
                  isActive={isActive(href)}
                  tooltip={label}
                  render={<Link href={href} />}
                >
                  <Icon />
                  <span>{label}</span>
                </SidebarMenuButton>
              </SidebarMenuItem>
            ))}
          </SidebarMenu>
        </SidebarGroup>
      </SidebarContent>

      <SidebarFooter>
        <div className="px-2 py-1 text-[11px] text-muted-foreground group-data-[collapsible=icon]:hidden">
          Order Management System
        </div>
      </SidebarFooter>

      <SidebarRail />
    </Sidebar>
  );
}
