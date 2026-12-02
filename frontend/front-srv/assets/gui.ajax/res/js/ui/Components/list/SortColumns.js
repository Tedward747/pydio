/*
 * Copyright 2007-2017 Charles du Jeu - Abstrium SAS <team (at) pyd.io>
 * This file is part of Pydio.
 *
 * Pydio is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Pydio is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public License
 * along with Pydio.  If not, see <http://www.gnu.org/licenses/>.
 *
 * The latest code can be found at <https://pydio.com>.
 */


import React from "react";
import Pydio from "pydio";
const {PydioContextConsumer} = Pydio.requireLib('boot');
import IconButtonMenu from '../menu/IconButtonMenu'
import {plainTableCellValue} from './TableListEntry';


function fitColumnWidth(header, list, columnKey, column, getColumnNodes, max) {
    const selector = '.material-list-entry .cell-' + CSS.escape(columnKey);
    const cells = Array.from(list.querySelectorAll(selector));
    const sample = cells[0];
    const copies = [header, ...cells].map(cell => {
        const copy = cell.cloneNode(true);
        const handle = copy.querySelector('[role="separator"]');
        if (handle) handle.remove();
        Object.assign(copy.style, {
            position: 'fixed', top: '0', left: '0', width: 'max-content', minWidth: '0',
            maxWidth: 'none', visibility: 'hidden', pointerEvents: 'none'
        });
        cell.parentElement.appendChild(copy);
        return copy;
    });
    let widest = 0;
    try {
        copies.forEach((copy, index) => {
            // Leave room for the divider on the header.
            widest = Math.max(widest, copy.getBoundingClientRect().width + (index === 0 ? 10 : 0));
        });
    } finally {
        copies.forEach(copy => copy.remove());
    }

    // Large lists render only some rows. Include the loaded values for text
    // columns as well, rather than sizing to the part currently on screen.
    const filename = columnKey === 'ajxp_label';
    if (sample && getColumnNodes && (filename || !column.renderCell) && widest < max) {
        const style = getComputedStyle(sample);
        const canvas = document.createElement('canvas').getContext('2d');
        if (canvas) {
            canvas.font = [style.fontStyle, style.fontWeight, style.fontSize, style.fontFamily].join(' ');
            const padding = parseFloat(style.paddingLeft) + parseFloat(style.paddingRight);
            const icon = filename ? 52 : 0;
            for (const node of getColumnNodes()) {
                const value = filename ? node.getLabel() : plainTableCellValue(node, columnKey);
                if (typeof value !== 'string' && typeof value !== 'number') continue;
                const line = String(value).replace(/[ \t\r\n\f]+/g, ' ').trim();
                widest = Math.max(widest, canvas.measureText(line).width + padding + icon);
                if (widest >= max) break;
            }
        }
    }
    return Math.ceil(widest);
}


// Update a CSS variable shared by the header and rows during the drag.
// Save only on release so dragging does not rebuild the virtual file list.
function ColumnResizeHandle({columnKey, column, getColumnNodes}) {
    const drag = React.useRef(null);
    const {variable, min, max, save} = column.resize;
    const stop = (event) => event.stopPropagation();
    const limit = (width) => Math.round(Math.min(max, Math.max(min, width)));

    const start = (event) => {
        if (event.button !== 0 || drag.current) return;
        event.preventDefault();
        stop(event);
        const handle = event.currentTarget;
        const cell = handle.parentElement;
        const list = cell.closest('.material-list.table-mode');
        if (!list) return;
        drag.current = {
            id: event.pointerId, list, x: event.clientX,
            scroll: list.scrollLeft,
            width: cell.getBoundingClientRect().width,
            previous: list.style.getPropertyValue(variable)
        };
        handle.setPointerCapture(event.pointerId);
    };
    const move = (event) => {
        const active = drag.current;
        if (!active || event.pointerId !== active.id) return;
        stop(event);
        const offset = event.clientX - active.x + active.list.scrollLeft - active.scroll;
        if (!active.moved && Math.abs(offset) < 2) return;
        active.moved = true;
        active.next = limit(active.width + offset);
        active.list.style.setProperty(variable, active.next + 'px');
    };
    const end = (event, commit) => {
        const active = drag.current;
        if (!active || event.pointerId !== active.id) return;
        stop(event);
        drag.current = null;
        if (!active.moved) return;
        if (commit) {
            save(active.next);
        } else if (active.previous) {
            active.list.style.setProperty(variable, active.previous);
        } else {
            active.list.style.removeProperty(variable);
        }
    };
    const reset = (event) => {
        stop(event);
        const list = event.currentTarget.closest('.material-list.table-mode');
        if (!list) return;
        list.style.removeProperty(variable);
        save(null);
    };
    const autoFit = (event) => {
        stop(event);
        const header = event.currentTarget.parentElement;
        const list = header.closest('.material-list.table-mode');
        if (!list) return;
        const width = limit(fitColumnWidth(header, list, columnKey, column, getColumnNodes, max));
        list.style.setProperty(variable, width + 'px');
        save(width);
    };
    const keyDown = (event) => {
        if (!['ArrowLeft', 'ArrowRight', 'Home', 'Enter'].includes(event.key)) return;
        event.preventDefault();
        if (event.key === 'Enter') {
            autoFit(event);
            return;
        }
        if (event.key === 'Home') {
            reset(event);
            return;
        }
        stop(event);
        const cell = event.currentTarget.parentElement;
        const list = cell.closest('.material-list.table-mode');
        if (!list) return;
        const width = limit(cell.getBoundingClientRect().width + (event.key === 'ArrowRight' ? 16 : -16));
        list.style.setProperty(variable, width + 'px');
        save(width);
    };

    return <span
        role="separator" aria-orientation="vertical" aria-label={column.label} tabIndex={0}
        style={{position: 'absolute', top: 0, bottom: 0, right: 0, width: 10,
            cursor: 'col-resize', touchAction: 'none', userSelect: 'none'}}
        onPointerDown={start} onPointerMove={move}
        onPointerUp={(event) => {move(event); end(event, true);}}
        onPointerCancel={(event) => end(event, false)}
        onLostPointerCapture={(event) => end(event, false)}
        onClick={stop} onDoubleClick={autoFit} onKeyDown={keyDown}
    >
        <span aria-hidden={true} style={{position: 'absolute', top: 12, bottom: 12,
            right: 4, borderRight: '1px solid currentColor', opacity: 0.35, pointerEvents: 'none'}}/>
    </span>;
}


class SortColumns extends React.Component {

    constructor(props) {
        super(props)
        this.state = {expandMore: false}
    }

    onMenuClicked(object){
        this.props.columnClicked(object.payload);
    }

    onHeaderClick(key, callback){
        let data = this.props.tableKeys[key];
        if(data && data['sortType'] && this.props.columnClicked){
            data['name'] = key;
            this.props.columnClicked(data, callback);
        }
    }

    getColumnsItems(displayMode, controller = null){

        const callback = () => {
            if(controller){
                controller.notify('actions_refreshed');
            }
        };
        const {pydio, tableKeys, sortingInfo, getColumnNodes} = this.props;
        const {expandMore} = this.state;

        const dataStatus = (key, data) => {
            let icon;
            let className = 'cell header_cell cell-' + key;
            let isActive;
            if(data['sortType']){
                className += ' sortable';
                if(sortingInfo && ( sortingInfo.attribute === key || (sortingInfo.remote && data.remoteSortAttribute && sortingInfo.attribute === data.remoteSortAttribute))){
                    if(data['sortType'] === 'number') {
                        icon = sortingInfo.direction === 'asc' ? 'mdi mdi-sort-numeric-ascending' : 'mdi mdi-sort-numeric-descending';
                    } else {
                        icon = sortingInfo.direction === 'asc' ? 'mdi mdi-sort-alphabetical-ascending' : 'mdi mdi-sort-alphabetical-descending';
                    }
                    className += ' active-sort-' + sortingInfo.direction;
                    isActive = true
                }
            }
            return {icon, className, isActive}
        }

        let userMetas = []
        let allKeys = {...tableKeys}
        if(displayMode === 'menu_data' && !expandMore) {
            Object.keys(allKeys).filter(key => key.indexOf('usermeta-') === 0).forEach(k => {
                userMetas.push({...allKeys[k], name: k})
                delete (allKeys[k])
            })
        }

        const entries = Object.keys(allKeys).map(key => {
            let data = allKeys[key];
            const style = data.width ? {width: data.width, minWidth: data.minWidth} : null;
            if (data.resize) style.position = 'relative';
            const {icon, className, isActive} = dataStatus(key, data)
            if(displayMode === 'menu') {
                data['name'] = key;
                return {
                    payload: data,
                    text: data['label'],
                    iconClassName: icon
                }
            }else if(displayMode === 'menu_data'){
                return {
                    name            : (
                        <span style={{display:'flex'}}>
                            <span style={{flex:1, fontWeight:isActive?500:'inherit'}}>{data['label']}</span>
                            {isActive && <span className={'mdi mdi-checkbox-marked-circle-outline'}/>}
                        </span>),
                    callback        : () => { this.onHeaderClick(key, callback) },
                    icon_class      : icon || 'mdi mdi-sort'// (data['sortType'] === 'number' ? 'mdi mdi-sort-numeric':'mdi mdi-sort-alphabetical')// '__INSET__'
                }
            }else{
                return (<span
                    key={key}
                    className={className}
                    style={style}
                    onClick={ () => {this.onHeaderClick(key, callback)} }
                >{data['label']}{data.resize && <ColumnResizeHandle columnKey={key} column={data} getColumnNodes={getColumnNodes}/>}</span>);
            }

        })

        if(userMetas.length) {
            entries.push({
                name: pydio.MessageHash['ajax_gui.sorter.metas.more'],
                icon_class: 'mdi mdi-tag-multiple-outline',
                subMenu:userMetas.map(meta => {
                    const {icon, className, isActive} = dataStatus(meta.name, meta)
                    const label = (
                        <span style={{display:'flex'}}>
                            <span style={{flex:1, fontWeight:isActive?500:'inherit'}}>{meta['label']}</span>
                            {isActive && <span className={'mdi mdi-checkbox-marked-circle-outline'}/>}
                        </span>
                    )
                    return {
                        text: label,
                        iconClassName:icon || 'mdi mdi-tag-outline',
                        payload:() => {this.onHeaderClick(meta.name, callback)}
                    }
                })
            })
        }

        return entries;

    }

    buildSortingMenuItems(controller){
        return this.getColumnsItems('menu_data', controller);
    }

    componentDidMount() {

        const sortAction = new Action({
            name:'sort_action',
            icon_class:'mdi mdi-sort-descending',
            text_id:450,
            title_id:450,
            text:this.props.getMessage(450),
            title:this.props.getMessage(450),
            hasAccessKey:false,
            subMenu:true,
            subMenuUpdateImage:true,
            weight: 50
        }, {
            selection:false,
            dir:true,
            actionBar:true,
            actionBarGroup:'display_toolbar',
            contextMenu:false,
            infoPanel:false
        }, {}, {}, {
            dynamicBuilder:this.buildSortingMenuItems.bind(this)
        });
        let buttons = new Map();
        buttons.set('sort_action', sortAction);
        this.props.pydio.getController().updateGuiActions(buttons);

    }

    componentWillUnmount() {
        this.props.pydio.getController().deleteFromGuiActions('sort_action');
    }

    render() {
        if(this.props.displayMode === 'hidden'){
            return null;
        } else if(this.props.displayMode === 'menu'){
            return (
                <IconButtonMenu buttonTitle="Sort by..." buttonClassName="mdi mdi-sort-descending" menuItems={this.getColumnsItems('menu', this.props.pydio.getController())} onMenuClicked={(o) => this.onMenuClicked(o)}/>
            );
        }else{
            return (
                <div className={"mui-toolbar-group mui-left"}>{this.getColumnsItems('header', this.props.pydio.getController())}</div>
            );
        }

    }
}

SortColumns = PydioContextConsumer(SortColumns);
export {SortColumns as default}