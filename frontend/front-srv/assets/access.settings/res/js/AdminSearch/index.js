import React, {useEffect, useRef, useState} from 'react'
import {FlatButton, RaisedButton, TextField, Toggle} from 'material-ui'
import PydioApi from 'pydio/http/api'

function request(method, body = null) {
    return PydioApi.getRestClient().callApi(
        '/config/search-engine', method, {}, {}, {}, {}, body, [],
        ['application/json'], ['application/json'], Object
    ).then(({data}) => data)
}

const delay = (ms) => new Promise(resolve => setTimeout(resolve, ms))

export function SearchEngine() {
    const [status, setStatus] = useState(null)
    const [enabled, setEnabled] = useState(false)
    const [extensions, setExtensions] = useState('')
    const [busy, setBusy] = useState('load')
    const [notice, setNotice] = useState('')
    const [error, setError] = useState('')
    const mounted = useRef(false)

    function update(next, resetForm = false) {
        if (!mounted.current) return
        setStatus(next)
        if (resetForm) {
            setEnabled(next.indexContent)
            setExtensions(next.plainTextExtensions)
        }
    }

    function showError(e) {
        if (!mounted.current) return
        const response = e.response || {}
        setError((response.body && (response.body.Message || response.body.message)) ||
            response.text || e.message || 'Search Engine request failed.')
    }

    async function load() {
        setBusy('load')
        setError('')
        try {
            update(await request('GET'), true)
        } catch (e) {
            showError(e)
        } finally {
            if (mounted.current) setBusy('')
        }
    }

    useEffect(() => {
        mounted.current = true
        load()
        return () => { mounted.current = false }
    }, [])

    async function run(action) {
        setBusy(action)
        setNotice('')
        setError('')
        try {
            const body = action === 'save'
                ? {action, indexContent: enabled, plainTextExtensions: extensions}
                : {action}
            await request('POST', body)
            if (!mounted.current) return
            if (action === 'save') {
                update(await request('GET'), true)
                if (mounted.current) setNotice('Settings saved. Reindex Documents to apply changes to existing files.')
            } else if (action === 'reindex') {
                setNotice('Documents reindex requested. Existing files will be processed in the background.')
            } else {
                const wantRunning = action === 'start'
                for (let attempt = 0; attempt < 12 && mounted.current; attempt++) {
                    await delay(1000)
                    if (!mounted.current) return
                    const next = await request('GET')
                    update(next)
                    if (next.running === wantRunning) return
                }
                if (mounted.current) setError('The service has not reached the requested state. Refresh to check again.')
            }
        } catch (e) {
            showError(e)
        } finally {
            if (mounted.current) setBusy('')
        }
    }

    const locked = !!busy
    const dirty = !!status && (enabled !== status.indexContent || extensions !== status.plainTextExtensions)
    const liveStatus = busy === 'start' ? 'Starting…' : busy === 'stop' ? 'Stopping…'
        : status ? (status.running ? 'Running' : 'Stopped') : 'Unknown'

    return (
        <section aria-label="Search Engine" style={{padding: '24px 32px', overflowY: 'auto', flex: 1}}>
            <h2>Search Engine</h2>
            <div style={{maxWidth: 480}}>
                <div style={{display: 'flex', alignItems: 'center', gap: 12}}>
                    <p role="status">Service status: <strong>{liveStatus}</strong></p>
                    <Toggle aria-label="Search Engine service" style={{width: 'auto'}}
                            toggled={!!(status && status.running)}
                            disabled={locked || !status || !status.canControl}
                            onToggle={(_, running) => {
                                if (running || window.confirm('Turn off the Search Engine? Search will be unavailable until you turn it back on.')) {
                                    run(running ? 'start' : 'stop')
                                }
                            }}/>
                </div>
                <FlatButton label="Refresh status" disabled={locked || dirty} onClick={load}/>
                <hr/>
                <Toggle label="Index Contents" toggled={enabled} disabled={locked || !status}
                        onToggle={(_, value) => setEnabled(value)}/>
                <TextField floatingLabelText="Plain Text Extensions" hintText="text,md,txt"
                           fullWidth value={extensions} disabled={locked || !status}
                           onChange={(_, value) => setExtensions(value)}/>
                <p>Comma-separated extensions. This affects file contents only, not filename searches.</p>
                <RaisedButton label="Save" primary disabled={locked || !dirty} onClick={() => run('save')}/>
                <hr/>
                <RaisedButton label="Reindex Documents"
                              disabled={locked || dirty || !status || !status.running || !status.canReindexDocuments}
                              onClick={() => run('reindex')}/>
                <p>Refreshes search for existing files in Documents without changing the files.</p>
                {notice && <p role="status">{notice}</p>}
                {error && <p role="alert">{error}</p>}
            </div>
        </section>
    )
}
