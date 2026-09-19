import { useState } from 'react'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Label } from '@/components/ui/label'
import { Select } from '@/components/ui/select'
import {
  Check,
  Gauge,
  SquarePen,
  X,
  Zap,
  Shield,
  Clock,
  Activity,
  ShieldAlert,
  Plus,
  FileCode,
  FolderOpen
} from 'lucide-react'
import { useToast } from '@/components/ui/toast'
import { useRateLimit, useUpdateRateLimit, useRateLimitStats } from '@/hooks/useApi'

type LimitType = 'basic' | 'attack' | 'error' | 'stream_tcp' | 'stream_udp'

export default function RateLimiter() {
  const { addToast } = useToast()
  const { data: rateLimitData, isLoading } = useRateLimit()
  const updateRateLimit = useUpdateRateLimit()
  const { data: statsData } = useRateLimitStats()

  const [editingType, setEditingType] = useState<LimitType | null>(null)
  const [editValues, setEditValues] = useState({
    duration: 0,
    count: 0,
    action: 'block',
    challenge_sec: 0,
  })

  const [newExtension, setNewExtension] = useState('')
  const [newPath, setNewPath] = useState('')

  const handleToggle = async (type: LimitType) => {
    if (!rateLimitData) return
    const currentConfig = rateLimitData[type]
    try {
      await updateRateLimit.mutateAsync({
        [type]: {
          ...currentConfig,
          enabled: !currentConfig.enabled,
        },
      })
      addToast(`${type.charAt(0).toUpperCase() + type.slice(1)} limit ${!currentConfig.enabled ? 'enabled' : 'disabled'}`, 'success')
    } catch (error: any) {
      const errorMessage = error?.message || 'Failed to update rate limit'
      addToast(errorMessage, 'error')
    }
  }

  const startEdit = (type: LimitType) => {
    if (!rateLimitData) return
    const config = rateLimitData[type]
    setEditingType(type)
    setEditValues({
      duration: config.duration,
      count: config.count,
      action: config.action || 'block',
      challenge_sec: config.challenge_sec,
    })
  }

  const cancelEdit = () => {
    setEditingType(null)
  }

  const saveEdit = async (type: LimitType) => {
    if (!rateLimitData) return
    try {
      await updateRateLimit.mutateAsync({
        [type]: {
          enabled: rateLimitData[type].enabled,
          duration: editValues.duration,
          count: editValues.count,
          action: editValues.action,
          challenge_sec: editValues.challenge_sec,
        },
      })
      addToast(`${type.charAt(0).toUpperCase() + type.slice(1)} limit updated`, 'success')
      setEditingType(null)
    } catch (error: any) {
      const errorMessage = error?.message || 'Failed to update rate limit'
      addToast(errorMessage, 'error')
    }
  }

  const addExtension = async () => {
    if (!rateLimitData || !newExtension.trim()) return
    const ext = newExtension.trim().startsWith('.') ? newExtension.trim() : `.${newExtension.trim()}`
    const current = rateLimitData.exclude?.extensions || []
    if (current.includes(ext)) {
      addToast('Extension already exists', 'error')
      return
    }
    try {
      await updateRateLimit.mutateAsync({
        exclude: {
          extensions: [...current, ext],
          paths: rateLimitData.exclude?.paths || [],
        },
      })
      addToast(`Added ${ext} to exclude list`, 'success')
      setNewExtension('')
    } catch (error: any) {
      addToast(error?.message || 'Failed to add extension', 'error')
    }
  }

  const removeExtension = async (ext: string) => {
    if (!rateLimitData) return
    const current = rateLimitData.exclude?.extensions || []
    try {
      await updateRateLimit.mutateAsync({
        exclude: {
          extensions: current.filter(e => e !== ext),
          paths: rateLimitData.exclude?.paths || [],
        },
      })
      addToast(`Removed ${ext} from exclude list`, 'success')
    } catch (error: any) {
      addToast(error?.message || 'Failed to remove extension', 'error')
    }
  }

  const addPath = async () => {
    if (!rateLimitData || !newPath.trim()) return
    const p = newPath.trim()
    const current = rateLimitData.exclude?.paths || []
    if (current.includes(p)) {
      addToast('Path already exists', 'error')
      return
    }
    try {
      await updateRateLimit.mutateAsync({
        exclude: {
          extensions: rateLimitData.exclude?.extensions || [],
          paths: [...current, p],
        },
      })
      addToast(`Added ${p} to exclude list`, 'success')
      setNewPath('')
    } catch (error: any) {
      addToast(error?.message || 'Failed to add path', 'error')
    }
  }

  const removePath = async (p: string) => {
    if (!rateLimitData) return
    const current = rateLimitData.exclude?.paths || []
    try {
      await updateRateLimit.mutateAsync({
        exclude: {
          extensions: rateLimitData.exclude?.extensions || [],
          paths: current.filter(path => path !== p),
        },
      })
      addToast(`Removed ${p} from exclude list`, 'success')
    } catch (error: any) {
      addToast(error?.message || 'Failed to remove path', 'error')
    }
  }

  const enabledCount = rateLimitData ? Object.values(rateLimitData).filter(l => l.enabled).length : 0
  const totalLimits = 3

  if (isLoading) {
    return (
      <div className="space-y-6 animate-in">
        <div className="space-y-2">
          <div className="h-6 w-48 bg-muted rounded animate-pulse"></div>
          <div className="h-4 w-64 bg-muted/50 rounded animate-pulse"></div>
        </div>
        <div className="border border-border rounded-lg p-6 space-y-4">
          {[...Array(6)].map((_, i) => (
            <div key={i} className="space-y-2">
              <div className="h-4 w-32 bg-muted rounded animate-pulse"></div>
              <div className="h-10 w-full bg-muted/50 rounded animate-pulse"></div>
            </div>
          ))}
        </div>
      </div>
    )
  }

  return (
    <div className="space-y-6 animate-in">
      {/* Header */}
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-xl font-semibold text-foreground tracking-tight">Rate Limiter</h1>
          <p className="text-sm text-muted-foreground mt-1">Global flood protection and request rate control</p>
        </div>
      </div>

      {/* Stats Cards */}
      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3 sm:gap-4">
        <Card className="shadow-none border-border overflow-hidden">
          <CardContent className="pt-6">
            <div className="flex items-center justify-between">
              <div>
                <p className="text-sm font-medium text-muted-foreground">Total Profiles</p>
                <div className="text-xl font-bold mt-1 text-foreground">{totalLimits}</div>
              </div>
              <div className="p-2 rounded-md icon-container-primary">
                <Gauge className="w-5 h-5" />
              </div>
            </div>
          </CardContent>
        </Card>
        <Card className="shadow-none border-border overflow-hidden">
          <CardContent className="pt-6">
            <div className="flex items-center justify-between">
              <div>
                <p className="text-sm font-medium text-muted-foreground">Active Limits</p>
                <div className="text-xl font-bold mt-1 text-foreground">{enabledCount}</div>
              </div>
              <div className="p-2 rounded-md icon-container-success">
                <Activity className="w-5 h-5" />
              </div>
            </div>
          </CardContent>
        </Card>
        <Card className="shadow-none border-border overflow-hidden">
          <CardContent className="pt-6">
            <div className="flex items-center justify-between">
              <div>
                <p className="text-sm font-medium text-muted-foreground">Global Status</p>
                <div className="mt-1">
                  <Badge className={`px-3 py-0.5 border-none shadow-none ${enabledCount > 0 ? 'action-allow' : 'bg-muted text-muted-foreground'}`}>
                    {enabledCount > 0 ? 'PROTECTED' : 'INACTIVE'}
                  </Badge>
                </div>
              </div>
              <div className="p-2 rounded-md icon-container-primary">
                <Shield className="w-5 h-5" />
              </div>
            </div>
          </CardContent>
        </Card>
        <Card className="shadow-none border-border overflow-hidden">
          <CardContent className="pt-6">
            <div className="flex items-center justify-between">
              <div>
                <p className="text-sm font-medium text-muted-foreground">Default Action</p>
                <div className="text-xl font-bold mt-1 text-foreground capitalize">
                  {rateLimitData?.basic?.action || 'Block'}
                </div>
              </div>
              <div className="p-2 rounded-md icon-container-warning">
                <Clock className="w-5 h-5" />
              </div>
            </div>
          </CardContent>
        </Card>
      </div>

      {/* Global Rate Limit Settings */}
      <Card className="shadow-none border-border overflow-hidden">
        <CardHeader className="py-5 border-b border-border/50 bg-muted/30">
          <div className="flex items-center gap-2">
            <ShieldAlert className="w-4 h-4 text-muted-foreground" />
            <CardTitle className="text-sm font-bold">System Flood Protection Profiles</CardTitle>
          </div>
        </CardHeader>
        <CardContent className="p-0">
          {!rateLimitData ? (
            <div className="py-20 text-center text-muted-foreground text-sm italic">Failed to load configuration</div>
          ) : (
            <>
              {/* Desktop Table View */}
              <div className="hidden md:block overflow-x-auto">
                <table className="w-full">
                  <thead className="sticky top-0 bg-background/95 backdrop-blur-sm border-b border-border/50 z-10">
                    <tr>
                      <th className="text-left text-xs font-semibold text-muted-foreground py-4 px-6">Limit Profile</th>
                      <th className="text-left text-xs font-semibold text-muted-foreground py-4 px-6">Threshold Configuration</th>
                      <th className="text-left text-xs font-semibold text-muted-foreground py-4 px-6 w-36">Action</th>
                      <th className="text-left text-xs font-semibold text-muted-foreground py-4 px-6 w-28">Events</th>
                      <th className="text-left text-xs font-semibold text-muted-foreground py-4 px-6 w-32">Status</th>
                      <th className="text-right text-xs font-semibold text-muted-foreground py-4 px-6 w-32">Actions</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-border/30">
                    {(['basic', 'attack', 'error', 'stream_tcp', 'stream_udp'] as LimitType[]).map((type) => {
                      const config = rateLimitData[type]
                      const isEditing = editingType === type

                      return (
                        <tr key={type} className="group hover:bg-muted/30 transition-colors">
                          <td className="py-4 px-6">
                            <div className="flex flex-col gap-1">
                              <div className="flex items-center gap-2">
                                <Zap className={`w-3.5 h-3.5 ${type === 'attack' ? 'icon-danger' : type === 'error' ? 'icon-warning' : 'icon-primary'}`} />
                                <span className="font-medium text-xs text-foreground capitalize">
                                  {type} Access Limit
                                </span>
                              </div>
                              <p className="text-sm text-muted-foreground pl-5.5">
                                {type === 'basic' ? 'Raw request flood per IP (all requests counted)' :
                                  type === 'attack' ? 'WAF violation repeat offender detection per IP' :
                                    type === 'error' ? 'Upstream error (4xx/5xx) repeat detection per IP' :
                                      type === 'stream_tcp' ? 'New TCP stream connections per IP (stream apps)' :
                                        'New UDP stream sessions per IP (stream apps)'}
                              </p>
                            </div>
                          </td>
                          <td className="py-4 px-6">
                            {isEditing ? (
                              <div className="flex items-center gap-4">
                                <div className="space-y-1">
                                  <Label className="font-bold text-muted-foreground">Duration (s)</Label>
                                  <Input
                                    type="number"
                                    value={editValues.duration}
                                    onChange={(e) => setEditValues({ ...editValues, duration: parseInt(e.target.value) || 0 })}
                                    className="w-20 h-8 text-xs border-input"
                                  />
                                </div>
                                <div className="space-y-1">
                                  <Label className="font-bold text-muted-foreground">Max reqs</Label>
                                  <Input
                                    type="number"
                                    value={editValues.count}
                                    onChange={(e) => setEditValues({ ...editValues, count: parseInt(e.target.value) || 0 })}
                                    className="w-20 h-8 text-xs border-input"
                                  />
                                </div>
                                <div className="space-y-1">
                                  <Label className="font-bold text-muted-foreground">Challenge (s)</Label>
                                  <Input
                                    type="number"
                                    value={editValues.challenge_sec}
                                    onChange={(e) => setEditValues({ ...editValues, challenge_sec: parseInt(e.target.value) || 0 })}
                                    className="w-20 h-8 text-xs border-input"
                                  />
                                </div>
                              </div>
                            ) : (
                              <div className="flex items-center gap-6">
                                <div className="flex flex-col">
                                  <span className="text-xs text-muted-foreground font-medium">Window</span>
                                  <span className="font-mono text-xs text-foreground">{config.duration}s</span>
                                </div>
                                <div className="flex flex-col">
                                  <span className="text-xs text-muted-foreground font-medium">Threshold</span>
                                  <span className="font-mono text-xs text-foreground">{config.count} Reqs</span>
                                </div>
                                <div className="flex flex-col">
                                  <span className="text-xs text-muted-foreground font-medium">Penalty</span>
                                  <span className="font-mono text-xs text-foreground">{config.challenge_sec}s</span>
                                </div>
                              </div>
                            )}
                          </td>
                          <td className="py-4 px-6">                         
                            {isEditing ? (
                              <Select
                                value={editValues.action}
                                onChange={(e) => setEditValues({ ...editValues, action: e.target.value })}
                                className="w-28 h-8 text-xs"
                              >                                
                                <option value="block">Block</option>
                                <option value="challenge">Challenge</option>
                              </Select>
                            ) : (
                              <Badge className={`px-2 py-0.5 border-none shadow-none capitalize ${config.action === 'block' ? 'action-block' : 'action-challenge'}`}>
                                {config.action || 'block'}
                              </Badge>
                            )}
                          </td>
                          <td className="py-4 px-6">
                            <div className="flex flex-col gap-0.5">
                              <span className="font-mono text-sm text-foreground">
                                {statsData ? (statsData[type] ?? 0).toLocaleString() : '0'}                        
                              </span>
                        
                            </div>
                          </td>
                          <td className="py-4 px-6">
                            <Switch
                              checked={config.enabled}
                              onCheckedChange={() => handleToggle(type)}
                              className="scale-90"
                            />
                          </td>
                          <td className="py-4 px-6 text-right">
                            <div className="flex items-center justify-end gap-1">
                              {isEditing ? (
                                <>
                                  <Button
                                    variant="ghost"
                                    size="icon"
                                    onClick={() => saveEdit(type)}
                                    className="h-8 w-8 hover:bg-muted"
                                  >
                                    <Check className="w-3.5 h-3.5 text-muted-foreground" />
                                  </Button>
                                  <Button
                                    variant="ghost"
                                    size="icon"
                                    onClick={cancelEdit}
                                    className="h-8 w-8 hover:bg-muted"
                                  >
                                    <X className="w-3.5 h-3.5 text-muted-foreground" />
                                  </Button>
                                </>
                              ) : (
                                <Button
                                  variant="ghost"
                                  size="icon"
                                  onClick={() => startEdit(type)}
                                  className="h-8 w-8 hover:bg-muted"
                                >
                                  <SquarePen className="w-3.5 h-3.5 text-muted-foreground" />
                                </Button>
                              )}
                            </div>
                          </td>
                        </tr>
                      )
                    })}
                  </tbody>
                </table>
              </div>

              {/* Mobile Card View */}
              <div className="md:hidden divide-y divide-border/50">
                {(['basic', 'attack', 'error', 'stream_tcp', 'stream_udp'] as LimitType[]).map((type) => {
                  const config = rateLimitData[type]
                  const isEditing = editingType === type

                  return (
                    <div key={type} className="p-4 space-y-4">
                      {/* Header */}
                      <div className="flex items-start justify-between">
                        <div className="flex flex-col gap-1">
                          <div className="flex items-center gap-2">
                            <Zap className={`w-4 h-4 ${type === 'attack' ? 'icon-danger' : type === 'error' ? 'icon-warning' : 'icon-primary'}`} />
                            <span className="font-medium text-sm text-foreground capitalize">
                              {type} Access Limit
                            </span>
                          </div>
                          <p className="text-xs text-muted-foreground pl-6">
                            {type === 'basic' ? 'Raw request flood per IP (all requests counted)' :
                              type === 'attack' ? 'WAF violation repeat offender detection per IP' :
                                type === 'error' ? 'Upstream error (4xx/5xx) repeat detection per IP' :
                                  type === 'stream_tcp' ? 'New TCP stream connections per IP (stream apps)' :
                                    'New UDP stream sessions per IP (stream apps)'}
                          </p>
                        </div>
                        <Switch
                          checked={config.enabled}
                          onCheckedChange={() => handleToggle(type)}
                          className="scale-90"
                        />
                      </div>

                      {/* Configuration */}
                      {isEditing ? (
                        <div className="space-y-3 bg-muted/50 p-3 rounded-lg">
                          <div className="grid grid-cols-3 gap-2">
                            <div className="space-y-1">
                              <Label className="font-bold text-muted-foreground">Duration (s)</Label>
                              <Input
                                type="number"
                                value={editValues.duration}
                                onChange={(e) => setEditValues({ ...editValues, duration: parseInt(e.target.value) || 0 })}
                                className="h-8 text-xs border-input"
                              />
                            </div>
                            <div className="space-y-1">
                              <Label className="font-bold text-muted-foreground">Max reqs</Label>
                              <Input
                                type="number"
                                value={editValues.count}
                                onChange={(e) => setEditValues({ ...editValues, count: parseInt(e.target.value) || 0 })}
                                className="h-8 text-xs border-input"
                              />
                            </div>
                            <div className="space-y-1">
                              <Label className="font-bold text-muted-foreground">Penalty (s)</Label>
                              <Input
                                type="number"
                                value={editValues.challenge_sec}
                                onChange={(e) => setEditValues({ ...editValues, challenge_sec: parseInt(e.target.value) || 0 })}
                                className="h-8 text-xs border-input"
                              />
                            </div>
                          </div>
                          <div className="space-y-1">
                            <Label className="font-bold text-muted-foreground">Action</Label>
                            <Select
                              value={editValues.action}
                              onChange={(e) => setEditValues({ ...editValues, action: e.target.value })}
                              className="h-8 text-xs"
                            >
                              <option value="block">Block</option>
                              <option value="challenge">Challenge</option>
                            </Select>
                          </div>
                        </div>
                      ) : (
                        <div className="grid grid-cols-4 gap-3">
                          <div className="flex flex-col bg-muted/50 p-2 rounded-lg">
                            <span className="text-sm text-muted-foreground font-medium">Window</span>
                            <span className="font-mono text-sm font-medium text-foreground mt-1">{config.duration}s</span>
                          </div>
                          <div className="flex flex-col bg-muted/50 p-2 rounded-lg">
                            <span className="text-sm text-muted-foreground font-medium">Threshold</span>
                            <span className="font-mono text-sm font-medium text-foreground mt-1">{config.count}</span>
                          </div>
                          <div className="flex flex-col bg-muted/50 p-2 rounded-lg">
                            <span className="text-sm text-muted-foreground font-medium">Penalty</span>
                            <span className="font-mono text-sm font-medium text-foreground mt-1">{config.challenge_sec}s</span>
                          </div>
                          <div className="flex flex-col bg-muted/50 p-2 rounded-lg">
                            <span className="text-sm text-muted-foreground font-medium">Action</span>
                            <Badge className={`mt-1 px-2 py-0.5 border-none shadow-none w-fit ${config.action === 'block' ? 'action-block' : 'action-challenge'}`}>
                              {config.action || 'block'}
                            </Badge>
                          </div>
                        </div>
                      )}

                      {/* Action & Response */}
                      <div className="flex items-center justify-between pt-2 border-t border-border/50">
                        <div className="flex items-center gap-3">
                          <div className="flex items-center gap-1.5">
                            <span className="text-sm text-muted-foreground font-medium">Events:</span>
                            <span className="font-mono text-xs font-medium text-foreground">
                              {statsData ? (statsData[type] ?? 0).toLocaleString() : '—'}
                            </span>
                          </div>
                        </div>
                        <div className="flex items-center gap-1">
                          {isEditing ? (
                            <>
                              <Button
                                variant="ghost"
                                size="icon"
                                onClick={() => saveEdit(type)}
                                className="h-8 w-8 hover:bg-muted"
                              >
                                <Check className="w-4 h-4 text-muted-foreground" />
                              </Button>
                              <Button
                                variant="ghost"
                                size="icon"
                                onClick={cancelEdit}
                                className="h-8 w-8 hover:bg-muted"
                              >
                                <X className="w-4 h-4 text-muted-foreground" />
                              </Button>
                            </>
                          ) : (
                            <Button
                              variant="ghost"
                              size="icon"
                              onClick={() => startEdit(type)}
                              className="h-8 w-8 hover:bg-muted"
                            >
                              <SquarePen className="w-4 h-4 text-muted-foreground" />
                            </Button>
                          )}
                        </div>
                      </div>
                    </div>
                  )
                })}
              </div>
            </>
          )}
        </CardContent>
      </Card>

      {/* Exclude from Flood Counting */}
      <Card className="shadow-none border-border overflow-hidden">
        <CardHeader className="py-5 border-b border-border/50 bg-muted/30">
          <div className="flex items-center gap-2">
            <Shield className="w-4 h-4 text-muted-foreground" />
            <CardTitle className="text-sm font-bold">Exclude from Flood Counting</CardTitle>
          </div>
          <p className="text-xs text-muted-foreground mt-1">Paths and extensions listed here will not be counted by the basic flood protector.</p>
        </CardHeader>
        <CardContent className="p-6 space-y-6">
          {/* Extensions */}
          <div className="space-y-3">
            <div className="flex items-center gap-2">
              <FileCode className="w-3.5 h-3.5 text-muted-foreground" />
              <Label className="font-bold text-foreground">File Extensions</Label>
            </div>
            <div className="flex flex-wrap gap-2">
              {(rateLimitData?.exclude?.extensions || []).map((ext) => (
                <Badge key={ext} variant="secondary" className="gap-1.5 pr-1 font-mono ">
                  {ext}
                  <button
                    onClick={() => removeExtension(ext)}
                    className="ml-1 rounded-full hover:bg-muted-foreground/20 p-0.5"
                  >
                    <X className="w-3 h-3" />
                  </button>
                </Badge>
              ))}
              {(!rateLimitData?.exclude?.extensions || rateLimitData.exclude.extensions.length === 0) && (
                <span className="text-xs text-muted-foreground italic">No extensions excluded</span>
              )}
            </div>
            <div className="flex items-center gap-2">
              <Input
                placeholder=".js"
                value={newExtension}
                onChange={(e) => setNewExtension(e.target.value)}
                onKeyDown={(e) => e.key === 'Enter' && addExtension()}
                className="w-32 h-8 text-xs font-mono"
              />
              <Button variant="outline" size="sm" onClick={addExtension} className="h-8 gap-1">
                <Plus className="w-3 h-3" />
                Add
              </Button>
            </div>
          </div>

          {/* Paths */}
          <div className="space-y-3">
            <div className="flex items-center gap-2">
              <FolderOpen className="w-3.5 h-3.5 text-muted-foreground" />
              <Label className="font-bold text-foreground">Path Prefixes</Label>
            </div>
            <div className="flex flex-wrap gap-2">
              {(rateLimitData?.exclude?.paths || []).map((p) => (
                <Badge key={p} variant="secondary" className="gap-1.5 pr-1 font-mono ">
                  {p}
                  <button
                    onClick={() => removePath(p)}
                    className="ml-1 rounded-full hover:bg-muted-foreground/20 p-0.5"
                  >
                    <X className="w-3 h-3" />
                  </button>
                </Badge>
              ))}
              {(!rateLimitData?.exclude?.paths || rateLimitData.exclude.paths.length === 0) && (
                <span className="text-xs text-muted-foreground italic">No paths excluded</span>
              )}
            </div>
            <div className="flex items-center gap-2">
              <Input
                placeholder="/api/realtime/"
                value={newPath}
                onChange={(e) => setNewPath(e.target.value)}
                onKeyDown={(e) => e.key === 'Enter' && addPath()}
                className="w-48 h-8 text-xs font-mono"
              />
              <Button variant="outline" size="sm" onClick={addPath} className="h-8 gap-1">
                <Plus className="w-3 h-3" />
                Add
              </Button>
            </div>
          </div>
        </CardContent>
      </Card>
    </div>
  )
}
