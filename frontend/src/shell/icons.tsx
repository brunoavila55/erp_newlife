import {
  Activity, Backpack, Briefcase, Settings, BarChart3, BookOpen, Boxes, Building2, Calendar, Camera, CheckSquare, Circle, FileText, HardHat, Inbox,
  LayoutDashboard, Link, List, MapPin, Network, NotebookText, Package, Percent, Phone, Plug, Route, ScanLine, Search, ShieldCheck,
  SlidersHorizontal, Truck, Users, Warehouse, Cpu, Tv, type LucideIcon,
} from 'lucide-react'

const ICONS: Record<string, LucideIcon> = {
  'layout-dashboard': LayoutDashboard,
  'file-text': FileText,
  'bar-chart': BarChart3,
  boxes: Boxes,
  phone: Phone,
  percent: Percent,
  list: List,
  sliders: SlidersHorizontal,
  camera: Camera,
  backpack: Backpack,
  warehouse: Warehouse,
  inbox: Inbox,
  users: Users,
  sim: Cpu,
  truck: Truck,
  package: Package,
  scan: ScanLine,
  search: Search,
  activity: Activity,
  route: Route,
  link: Link,
  network: Network,
  'check-square': CheckSquare,
  calendar: Calendar,
  'shield-check': ShieldCheck,
  'hard-hat': HardHat,
  notebook: NotebookText,
  'book-open': BookOpen,
  building: Building2,
  'map-pin': MapPin,
  plug: Plug,
  tv: Tv,
  briefcase: Briefcase,
  settings: Settings,
}

export function Icon({ name, size = 17, className }: { name: string; size?: number; className?: string }) {
  const C = ICONS[name] ?? Circle
  return <C size={size} aria-hidden strokeWidth={1.9} className={className} />
}
