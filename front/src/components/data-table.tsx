import type { ReactNode } from "react";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Skeleton } from "@/components/ui/skeleton";
import { EmptyState } from "@/components/empty-state";

export interface Column<T> {
  header: string;
  accessorKey?: keyof T;
  cell?: (row: T) => ReactNode;
}

interface DataTableProps<T> {
  columns: Column<T>[];
  data: T[] | undefined;
  isLoading: boolean;
  emptyMessage?: string;
  emptyDescription?: string;
  emptyAction?: ReactNode;
}

export function DataTable<T>({ columns, data, isLoading, emptyMessage = "No data", emptyDescription, emptyAction }: DataTableProps<T>) {
  function renderCell(row: T, col: Column<T>) {
    return col.cell
      ? col.cell(row)
      : col.accessorKey
        ? String((row as Record<string, unknown>)[col.accessorKey as string] ?? "")
        : null;
  }

  if (isLoading) {
    return (
      <div className="space-y-3">
        {Array.from({ length: 5 }).map((_, i) => (
          <Skeleton key={i} className="h-12 w-full" />
        ))}
      </div>
    );
  }

  if (!data || data.length === 0) {
    return <EmptyState title={emptyMessage} description={emptyDescription} action={emptyAction} />;
  }

  const [lead, ...rest] = columns;
  // What can be done with a row comes last.
  const actions = rest.find((col) => !col.header || col.header === "Actions");
  const facts = rest.filter((col) => col !== actions);
  return (
    <div className="overflow-hidden rounded-xl border bg-card">
      <div className="hidden lg:block">
        <Table className="min-w-full whitespace-nowrap">
          <TableHeader>
            <TableRow className="hover:bg-transparent">
              {columns.map((col) => (
                <TableHead key={col.header}>{col.header}</TableHead>
              ))}
            </TableRow>
          </TableHeader>
          <TableBody>
            {data.map((row, i) => (
              <TableRow key={i}>
                {columns.map((col) => (
                  <TableCell key={col.header}>{renderCell(row, col)}</TableCell>
                ))}
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      {/* On a narrow screen each row is a block: what it is, then the rest of
          it with its names on the left. */}
      <div className="divide-y lg:hidden">
        {data.map((row, i) => (
          <div key={i} className="space-y-2.5 p-4">
            <div className="flex items-start justify-between gap-3">
              {lead && (
                <div className="min-w-0 flex-1 text-sm break-words">{renderCell(row, lead)}</div>
              )}
              {actions && <div className="shrink-0">{renderCell(row, actions)}</div>}
            </div>
            {facts.map((col) => (
              <div
                key={col.header}
                className="grid grid-cols-[6.5rem_minmax(0,1fr)] items-baseline gap-3 text-sm"
              >
                <div className="text-xs text-muted-foreground">{col.header}</div>
                <div className="min-w-0 break-words">{renderCell(row, col)}</div>
              </div>
            ))}
          </div>
        ))}
      </div>
    </div>
  );
}
