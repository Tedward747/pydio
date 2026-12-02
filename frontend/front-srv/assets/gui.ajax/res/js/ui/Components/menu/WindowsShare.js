// A workspace mapping is a UNC directory, not a URL or a command.
const invalidSegment = /[<>:"/\\|?*\x00-\x1f]|[. ]$/;
const deviceName = /^(?:con|prn|aux|nul|com[1-9¹²³]|lpt[1-9¹²³]) *(?:\.|$)/i;
const documentTypes = /\.(?:pdf|txt|md|csv|log|docx|xlsx|pptx|odt|ods|odp|rtf|jpg|jpeg|png|gif|webp|bmp|tiff?|heic|mp3|wav|flac|m4a|mp4|mkv|mov|webm|stl|3mf|obj|step|stp|zip|7z|rar|tar|gz)$/i;

function validSegment(part) {
    return !!part && !invalidSegment.test(part) && !deviceName.test(part);
}

export function windowsShareParts(value) {
    if (typeof value !== 'string' || !value.startsWith('\\\\')) {
        return null;
    }
    const [host, ...folders] = value.slice(2).replace(/\\+$/, '').split('\\');
    if (!/^[a-z0-9-]+(?:\.[a-z0-9-]+)*$/i.test(host) || !folders.length || !folders.every(validSegment)) {
        return null;
    }
    return [host, ...folders];
}

export function originalFileUrl(root, path) {
    const share = windowsShareParts(root);
    if (!share || typeof path !== 'string' || !path.startsWith('/')) {
        return null;
    }
    const [host, ...folders] = share;
    const parts = path.slice(1).split('/');
    if (parts[0].toLowerCase() === 'recycle_bin' || !parts.every(validSegment) || !documentTypes.test(parts[parts.length - 1])) {
        return null;
    }
    try {
        return 'file://' + host + '/' + [...folders, ...parts].map(encodeURIComponent).join('/');
    } catch (e) {
        return null;
    }
}
