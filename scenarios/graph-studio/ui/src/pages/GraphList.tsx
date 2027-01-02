import { useState } from 'react'
import type { ChangeEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from 'react-router-dom'
import { api, GraphCollection, GraphSummary, PluginCollection, PluginSummary } from '../api/client'
import { Spinner } from "@vrooli/react-component-library/Spinner/1"
import { Badge } from '@vrooli/react-component-library/Badge/1'
import { Button } from '@vrooli/react-component-library/Button/2'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@vrooli/react-component-library/Card/1'
import { Input } from "@vrooli/react-component-library/Input/1"
import { Select } from '@vrooli/react-component-library/Select/1'
import {
  Table as RclTable,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@vrooli/react-component-library/Table/1'
import { Plus, Pencil, Trash2, Filter } from 'lucide-react'

function GraphList() {
  const navigate = useNavigate()
  const [filter, setFilter] = useState('')
  const [typeFilter, setTypeFilter] = useState('')

  const { data: graphs, isLoading } = useQuery<GraphCollection>({
    queryKey: ['graphs', typeFilter],
    queryFn: () => api.getGraphs({ type: typeFilter || undefined }),
  })

  const { data: plugins } = useQuery<PluginCollection>({
    queryKey: ['plugins'],
    queryFn: () => api.getPlugins(),
  })

  if (isLoading) {
    return <div className="flex flex-col items-center justify-center gap-3 py-12 text-center">
      <Spinner label="Loading graphs..." className="[--icon-size-md:40px]" />
      <p aria-hidden="true" className="max-w-sm text-sm font-medium text-muted-foreground">Loading graphs...</p>
    </div>
  }

  const filteredGraphs = (graphs?.data ?? []).filter((graph: GraphSummary) => {
    const query = filter.toLowerCase()
    return (
      graph.name.toLowerCase().includes(query) ||
      (graph.description?.toLowerCase() ?? '').includes(query)
    )
  })

  return (
    <div className="space-y-6">
      <div className="flex flex-col gap-4 md:flex-row md:items-end md:justify-between">
        <div className="space-y-1">
          <h1 className="text-3xl font-semibold tracking-tight text-foreground">
            Graph workspace
          </h1>
          <p className="text-sm text-muted-foreground md:max-w-2xl">
            Browse, refactor, and deploy every graph model in your portfolio with rich metadata, filters, and lightning-fast previews.
          </p>
        </div>
        <Button className="gap-2" onClick={() => navigate("/graphs/new")} variant="primary" size="md" shape="square">
          <Plus className="h-4 w-4" />
          New graph
        </Button>
      </div>

      <Card className="border border-dashed border-primary/20">
        <CardHeader>
          <div className="flex flex-wrap items-center justify-between gap-4">
            <div>
              <CardTitle>Filters</CardTitle>
              <CardDescription>Focus on the graphs that matter right now.</CardDescription>
            </div>
            <Button variant="ghost" size="sm" className="gap-2" shape="square">
              <Filter className="h-4 w-4" />
              Save view
            </Button>
          </div>
        </CardHeader>
        <CardContent className="grid gap-4 md:grid-cols-3">
          <div className="md:col-span-2">
            <Input
              type="search"
              placeholder="Search by name, tag, or description"
              value={filter}
              onChange={(event: ChangeEvent<HTMLInputElement>) => setFilter(event.target.value)}
            />
          </div>
          <Select
            value={typeFilter}
            onChange={(event: ChangeEvent<HTMLSelectElement>) => setTypeFilter(event.target.value)}
            aria-label="Graph type"
            options={[
              { value: "", label: "All graph types" },
              ...(plugins?.data ?? []).map((plugin: PluginSummary) => ({ value: plugin.id, label: plugin.name })),
            ]}
          />
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <div className="flex flex-wrap items-center justify-between gap-4">
            <div>
              <CardTitle>Graph library</CardTitle>
              <CardDescription>
                {filteredGraphs.length} models in scope. Sort by type, updated time, or ownership.
              </CardDescription>
            </div>
            <Button variant="outline" size="sm" className="gap-2" shape="square">
              Export CSV
            </Button>
          </div>
        </CardHeader>
        <CardContent className="overflow-x-auto">
          {filteredGraphs.length === 0 ? (
            <div className="flex flex-col items-center justify-center gap-3 rounded-lg border border-dashed border-border/60 bg-muted/40 p-8 text-center">
              <p className="text-sm font-medium text-muted-foreground">
                No graphs match this filter set yet.
              </p>
              <Button variant="primary" className="gap-2" size="md" shape="square">
                <Plus className="h-4 w-4" />
                Create graph
              </Button>
            </div>
          ) : (
          <RclTable mode="semantic" className="min-w-full">
              <TableHeader>
                <TableRow>
                  <TableHead className="w-[220px]">Name</TableHead>
                  <TableHead>Type</TableHead>
                  <TableHead>Updated</TableHead>
                  <TableHead className="w-[160px]">Status</TableHead>
                  <TableHead className="w-[160px] text-right">Actions</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {filteredGraphs.map((graph) => (
                  <TableRow key={graph.id} className="bg-card/40 hover:bg-primary/5">
                    <TableCell className="font-medium text-foreground">
                      <Link to={`/graphs/${graph.id}`} className="hover:text-primary">
                        {graph.name}
                      </Link>
                    </TableCell>
                    <TableCell>
                      <Badge tone="neutral" className="capitalize">
                        {graph.type}
                      </Badge>
                    </TableCell>
                    <TableCell>
                      {new Date(graph.updated_at).toLocaleDateString()}
                    </TableCell>
                    <TableCell>
                      <Badge tone="neutral" className="capitalize">
                        {graph.status ?? 'Ready'}
                      </Badge>
                    </TableCell>
                    <TableCell className="text-right">
                      <div className="flex items-center justify-end gap-2">
                        <Button variant="ghost" size="sm" className="gap-2" onClick={() => navigate(`/graphs/${graph.id}`)} shape="square">
                          <Pencil className="h-4 w-4" />
                          Edit
                        </Button>
                        <Button variant="ghost" size="sm" className="gap-2 text-destructive" shape="square">
                          <Trash2 className="h-4 w-4" />
                          Delete
                        </Button>
                      </div>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
          </RclTable>
          )}
        </CardContent>
      </Card>
    </div>
  )
}

export default GraphList
