import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useApps, useDeleteApp, useToggleUnderAttackMode, useSetAppEnabled } from '@/hooks/useApi'
import { Card, CardContent } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription, DialogFooter } from '@/components/ui/dialog'
import { useToast } from '@/components/ui/toast'
import { Plus, Trash2, SquarePen, Globe, Server, ArrowRightLeft, Shield, ExternalLink, Zap } from 'lucide-react'
import type { App } from '@/lib/api-client'

function isStreamApp(app: App): boolean {
  return app.config.upstreams?.length > 0 &&
    (app.config.upstreams[0].scheme === 'tcp' || app.config.upstreams[0].scheme === 'udp')
}

function HealthIndicator({ app }: { app: App }) {
  if (!app.config.health_check?.enabled) {
    return <span className="text-muted-foreground">—</span>
  }

  const upstreams = app.config.upstreams?.filter(u => u.enabled) || []
  const total = upstreams.length
  const up = upstreams.filter(u => u.healthy === true).length
  const down = upstreams.some(u => u.healthy === false)

  const dot = down
    ? 'bg-danger'
    : total > 0 && up === total
      ? 'bg-success animate-pulse motion-reduce:animate-none'
      : 'bg-muted-foreground/40'

  return (
    <span className="inline-flex items-center gap-1.5">
      <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${dot}`} />
      <span className="text-xs text-muted-foreground">{up}/{total}</span>
    </span>
  )
}

export default function Applications() {
  const navigate = useNavigate()
  const { data: apps, isLoading, error } = useApps()
  const deleteApp = useDeleteApp()
  const toggleUnderAttack = useToggleUnderAttackMode()
  const setAppEnabled = useSetAppEnabled()
  const { addToast } = useToast()

  const [isDeleteOpen, setIsDeleteOpen] = useState(false)
  const [selectedApp, setSelectedApp] = useState<App | null>(null)

  const handleDelete = (app: App) => {
    setSelectedApp(app)
    setIsDeleteOpen(true)
  }

  const handleDeleteConfirm = async () => {
    if (!selectedApp) return
    try {
      await deleteApp.mutateAsync(selectedApp.id)
      addToast('Application deleted', 'success')
      setIsDeleteOpen(false)
    } catch (err: any) {
      addToast(err?.message || 'Failed to delete application', 'error')
    }
  }

  const handleToggleEnabled = (app: App, enabled: boolean) => {
    setAppEnabled.mutate({ appId: app.id, enabled }, {
      onSuccess: () => addToast(enabled ? `${app.domain} enabled` : `${app.domain} disabled`, 'success'),
      onError: (err: Error) => addToast(err.message || 'Failed to update application', 'error'),
    })
  }

  const handleToggleAttack = async (app: App, enabled: boolean) => {
    try {
      await toggleUnderAttack.mutateAsync({ appId: app.id, enabled })
      addToast(enabled ? 'Under Attack mode enabled' : 'Under Attack mode disabled', 'success')
    } catch (err: any) {
      addToast(err?.message || 'Failed to toggle Under Attack mode', 'error')
    }
  }

  if (isLoading) {
    return (
      <div className="flex items-center justify-center h-64">
        <p className="text-muted-foreground text-sm">Loading applications...</p>
      </div>
    )
  }

  if (error) {
    return (
      <div className="flex items-center justify-center h-64">
        <p className="text-danger text-sm">Failed to load applications.</p>
      </div>
    )
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h1 className="text-2xl font-bold text-foreground">Applications</h1>
          <p className="text-sm text-muted-foreground mt-1">Manage protected domains and upstream servers.</p>
        </div>
        <Button onClick={() => navigate('/applications/create')} className="shadow-none w-full sm:w-auto">
          <Plus className="w-4 h-4 mr-2" /> Add App
        </Button>
      </div>

      {apps && apps.length > 0 ? (
        <Card className="overflow-hidden">
          <div className="overflow-x-auto">
            <table className="w-full min-w-200 text-sm">
              <thead>
                <tr className="bg-muted border-b border-border">
                  <th className="text-left px-6 py-3.5 text-xs font-semibold text-muted-foreground">Domain</th>
                  <th className="text-left px-6 py-3.5 text-xs font-semibold text-muted-foreground">Mode</th>
                  <th className="text-left px-6 py-3.5 text-xs font-semibold text-muted-foreground">Upstreams</th>
                  <th className="text-left px-6 py-3.5 text-xs font-semibold text-muted-foreground">Health</th>
                  <th className="text-left px-6 py-3.5 text-xs font-semibold text-muted-foreground">Status</th>
                  <th className="text-left px-6 py-3.5 text-xs font-semibold text-muted-foreground">Under Attack</th>
                  <th className="text-right px-6 py-3.5 text-xs font-semibold text-muted-foreground">Actions</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border">
                {apps.map((app) => {
                  const stream = isStreamApp(app)
                  const scheme = stream ? app.config.upstreams[0].scheme.toUpperCase() : 'HTTP'
                  const linkHref = stream
                    ? `https://${app.domain}:${app.config.listen_port || '?'}`
                    : `https://${app.domain}`

                  return (
                    <tr key={app.id} className="hover:bg-muted/50 transition-colors">
                      <td className="px-6 py-3.5">
                        <div className="flex items-center gap-2">
                          {stream ? (
                            <Zap className="w-3.5 h-3.5 text-warning shrink-0" />
                          ) : (
                            <Globe className="w-3.5 h-3.5 text-muted-foreground shrink-0" />
                          )}
                          <button
                            onClick={() => navigate(`/applications/edit/${app.id}`)}
                            className="text-sm font-medium text-foreground hover:text-primary transition-colors truncate"
                          >
                            {app.domain}
                          </button>
                          {stream && (
                            <span className="font-mono text-xs text-warning shrink-0">
                              :{app.config.listen_port || 'auto'}
                            </span>
                          )}
                          <a
                            href={linkHref}
                            target={stream ? undefined : '_blank'}
                            rel={stream ? undefined : 'noopener noreferrer'}
                            className="text-muted-foreground hover:text-foreground transition-colors shrink-0"
                            title={stream ? `Stream port: ${app.config.listen_port || 'auto'}` : undefined}
                          >
                            <ExternalLink className="w-3 h-3" />
                          </a>
                        </div>
                      </td>

                      <td className="px-6 py-3.5">
                        {stream ? (
                          <Badge className=" font-mono bg-warning/10 text-warning border-warning/20">
                            {scheme}
                          </Badge>
                        ) : (
                          <Badge className=" font-mono bg-primary/10 text-primary border-primary/20">
                            {scheme}
                          </Badge>
                        )}
                      </td>

                      <td className="px-6 py-3.5">
                        <span className="flex items-center gap-1.5 text-xs text-muted-foreground font-mono">
                          <Server className="w-3 h-3" />
                          {app.config.upstreams?.length || 0}
                          <ArrowRightLeft className="w-3 h-3 ml-1" />
                          {app.config.lb_method}
                        </span>
                      </td>

                      <td className="px-6 py-3.5 text-xs">
                        <HealthIndicator app={app} />
                      </td>

                      <td className="px-6 py-3.5">
                        <div className="flex items-center gap-2">
                          <Switch
                            checked={app.enabled}
                            onCheckedChange={(checked) => handleToggleEnabled(app, checked)}
                          />
                          <span className={`text-xs ${app.enabled ? 'text-success' : 'text-muted-foreground'}`}>
                            {app.enabled ? 'Active' : 'Disabled'}
                          </span>
                        </div>
                      </td>

                      <td className="px-6 py-3.5">
                        <div className="flex items-center gap-2.5">
                          <div title={stream ? 'Under Attack mode requires HTTP mode. Not available for TCP/UDP applications.' : undefined}>
                            <Switch
                              checked={app.under_attack_mode}
                              disabled={stream}
                              onCheckedChange={(checked) => handleToggleAttack(app, checked)}
                            />
                          </div>
                          <Shield className="w-3.5 h-3.5 text-muted-foreground shrink-0" />
                          {app.under_attack_mode && (
                            <Badge className="action-block border-none animate-pulse">
                              Under Attack
                            </Badge>
                          )}
                        </div>
                      </td>

                      <td className="px-6 py-3.5">
                        <div className="flex items-center justify-end gap-2">
                          <Button
                            variant="outline"
                            size="sm"
                            className="px-2 border-border text-foreground"
                            onClick={() => navigate(`/applications/edit/${app.id}`)}
                            title="Edit"
                          >
                            <SquarePen className="w-3.5 h-3.5" />
                          </Button>
                          <Button
                            variant="outline"
                            size="sm"
                            className="px-2 border-border text-danger hover:text-danger"
                            onClick={() => handleDelete(app)}
                            title="Delete"
                          >
                            <Trash2 className="w-3.5 h-3.5" />
                          </Button>
                        </div>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        </Card>
      ) : (
        <Card className="border-dashed border-2 border-border shadow-none">
          <CardContent className="text-center py-16">
            <div className="w-12 h-12 bg-muted rounded-full flex items-center justify-center mx-auto mb-4">
              <Globe className="w-6 h-6 icon-neutral" />
            </div>
            <p className="text-sm font-medium text-foreground mb-4">No applications configured yet</p>
            <Button size="sm" onClick={() => navigate('/applications/create')} className="shadow-none">
              <Plus className="w-4 h-4 mr-2" /> Add Your First Application
            </Button>
          </CardContent>
        </Card>
      )}

      <Dialog open={isDeleteOpen} onOpenChange={setIsDeleteOpen}>
        <DialogContent className="max-w-sm">
          <DialogHeader>
            <DialogTitle className="text-lg font-bold text-foreground">Delete Application</DialogTitle>
            <DialogDescription className="text-sm">
              Are you sure you want to delete <span className="font-medium text-foreground">{selectedApp?.domain}</span>? This action cannot be undone and will stop protection for this domain.
            </DialogDescription>
          </DialogHeader>
          <DialogFooter className="mt-4">
            <Button variant="ghost" onClick={() => setIsDeleteOpen(false)}>Cancel</Button>
            <Button variant="destructive" onClick={handleDeleteConfirm} className="shadow-none">Delete Application</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
