// El hall del edificio de COGO.
//
// Reglas de este archivo (las revisa una prueba):
//  - todo lo que viene de una persona o de un agente (nombres de oficinas, de llaves, correos) entra a la página
//    con textContent o con nodos de texto, nunca como HTML;
//  - los avisos y las confirmaciones son modales propios, nunca los del navegador;
//  - toda tabla lleva el paginador de la regla de Diego (10, 25, 50, Todas o Personalizado de 1 a 1000, 25 por
//    defecto, el rango visible, los botones de página, se recuerda por tabla y vuelve a la página 1 al filtrar u
//    ordenar).
'use strict';
(() => {
  const NS = 'http://www.w3.org/2000/svg';
  const ZONA = 'America/Argentina/Buenos_Aires';

  // ---------- tema ----------
  const temaOscuro = () => { try { return localStorage.getItem('cogo.theme') === 'dark'; } catch (_) { return false; } };
  const aplicarTema = () => { if (temaOscuro()) document.documentElement.dataset.theme = 'dark'; else delete document.documentElement.dataset.theme; };
  aplicarTema();

  // ---------- armar nodos ----------
  function agregar(el, hijos) {
    for (const c of hijos.flat(Infinity)) {
      if (c === null || c === undefined || c === false) continue;
      el.append(c instanceof Node ? c : document.createTextNode(String(c)));
    }
  }
  // h(etiqueta, atributos, ...hijos): los hijos de texto van como texto; un atributo en false o null no se pone.
  function h(etiqueta, atributos, ...hijos) {
    const el = document.createElement(etiqueta);
    if (atributos) {
      for (const [k, v] of Object.entries(atributos)) {
        if (v === null || v === undefined || v === false) continue;
        if (k === 'class') el.className = v;
        else if (k.startsWith('on') && typeof v === 'function') el.addEventListener(k.slice(2), v);
        else if (v === true) el.setAttribute(k, '');
        else el.setAttribute(k, String(v));
      }
    }
    agregar(el, hijos);
    return el;
  }
  function ic(id) {
    const s = document.createElementNS(NS, 'svg');
    s.setAttribute('class', 'ic');
    s.setAttribute('aria-hidden', 'true');
    s.setAttribute('focusable', 'false');
    const u = document.createElementNS(NS, 'use');
    u.setAttribute('href', '#' + id);
    s.append(u);
    return s;
  }
  const $ = (sel, raiz = document) => raiz.querySelector(sel);

  // ---------- formatos ----------
  const esDia = (s) => /^\d{4}-\d{2}-\d{2}$/.test(s || '');
  // Las llaves migradas traen el día (2026-07-01) y las nuevas el instante (RFC 3339): las dos se muestran bien.
  function fecha(s) {
    if (!s) return '—';
    if (esDia(s)) { const [a, m, d] = s.split('-'); return `${d}/${m}/${a}`; }
    const t = new Date(s);
    if (Number.isNaN(t.getTime())) return String(s);
    return new Intl.DateTimeFormat('es-AR', { timeZone: ZONA, day: '2-digit', month: '2-digit', year: 'numeric' }).format(t);
  }
  function fechaHora(s) {
    if (!s) return '—';
    if (esDia(s)) return fecha(s);
    const t = new Date(s);
    if (Number.isNaN(t.getTime())) return String(s);
    return new Intl.DateTimeFormat('es-AR', { timeZone: ZONA, day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit', hour12: false }).format(t);
  }
  function hace(s) {
    if (!s) return 'nunca';
    if (esDia(s)) return fecha(s);
    const t = new Date(s).getTime();
    if (Number.isNaN(t)) return String(s);
    const seg = Math.max(0, Math.round((Date.now() - t) / 1000));
    if (seg < 90) return 'recién';
    const min = Math.round(seg / 60);
    if (min < 60) return `hace ${min} min`;
    const hs = Math.round(min / 60);
    if (hs < 36) return `hace ${hs} ${hs === 1 ? 'hora' : 'horas'}`;
    const d = Math.round(hs / 24);
    return `hace ${d} días`;
  }
  function bytes(n) {
    if (!n) return '0 B';
    const u = ['B', 'KB', 'MB', 'GB', 'TB'];
    let i = 0; let v = n;
    while (v >= 1024 && i < u.length - 1) { v /= 1024; i++; }
    return `${v >= 10 || i === 0 ? Math.round(v) : v.toFixed(1)} ${u[i]}`.replace('.', ',');
  }
  const hoyDia = () => new Date().toISOString().slice(0, 10);
  const inicial = (s) => (String(s || '?').trim()[0] || '?').toUpperCase();
  const plural = (n, uno, varios) => `${n} ${n === 1 ? uno : varios}`;

  // ---------- la API ----------
  class ErrorApi extends Error {
    constructor(mensaje, estado) { super(mensaje); this.estado = estado; }
  }
  async function api(metodo, ruta, cuerpo) {
    let resp;
    try {
      resp = await fetch('api/' + ruta, {
        method: metodo,
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
        body: metodo === 'GET' ? undefined : JSON.stringify(cuerpo === undefined ? {} : cuerpo),
      });
    } catch (_) {
      throw new ErrorApi('No se pudo conectar con el edificio. Revisá tu conexión.', 0);
    }
    let datos = null;
    try { datos = await resp.json(); } catch (_) { /* sin cuerpo */ }
    if (!resp.ok) {
      if (resp.status === 401) { mostrarEntrada(); throw new ErrorApi('Tenés que entrar de nuevo.', 401); }
      throw new ErrorApi((datos && datos.error) || 'Algo salió mal. Probá de nuevo.', resp.status);
    }
    return datos;
  }

  // ---------- estado ----------
  const E = {
    yo: null, solapa: 'oficinas', vista: 'edificio', id: null,
    det: null, llaves: null, vinculos: null, herramientas: null,
    buscar: '', admin: {}, tablas: {}, cargado: 0,
  };
  try { if (localStorage.getItem('cogo.hall.vista') === 'hall') E.vista = 'hall'; } catch (_) { /* sin almacenamiento */ }

  const SOLAPAS_ADMIN = [
    { k: 'personas', t: 'Personas' }, { k: 'todas', t: 'Todas las oficinas' }, { k: 'vinculos', t: 'Vínculos' },
    { k: 'auditoria', t: 'Auditoría' }, { k: 'cerradas', t: 'Cerradas' },
  ];
  const tipoTexto = (o) => (o.tipo === 'personal' ? 'Oficina personal' : 'Oficina compartida');
  const papelTexto = (p) => (p === 'titular' ? 'Titular' : 'Miembro');
  const esTitular = () => !!(E.det && E.det.titular);

  // ---------- avisos ----------
  function avisar(texto, tipo) {
    const caja = $('#avisos');
    const quitar = () => t.remove();
    const t = h('div', { class: 'toast' + (tipo === 'mal' ? ' mal' : '') }, h('span', null, texto),
      h('button', { type: 'button', 'aria-label': 'Cerrar el aviso', onclick: quitar }, ic('i-x')));
    caja.append(t);
    setTimeout(quitar, tipo === 'mal' ? 9000 : 6000);
  }

  // ---------- modales propios ----------
  let contadorModales = 0;
  const FOCALES = 'button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), a[href]';
  // modal({titulo, cuerpo, acciones:[{texto, tipo, fn}], ancho, cerrarAlFondo}). La acción «primaria» es la que envía el
  // formulario con Enter. fn puede ser async: si falla, el mensaje queda adentro del modal y el modal sigue abierto;
  // si devuelve false, no se cierra.
  function modal(opc) {
    const previo = document.activeElement;
    const idTitulo = 'modal-tit-' + (++contadorModales);
    const error = h('div', { class: 'modal-error', role: 'alert', hidden: true });
    let ocupado = false;
    let fondo;
    const cerrar = () => {
      fondo.remove();
      // El foco vuelve a quien abrió el modal, salvo que haya quedado otro modal abierto (la llave nueva se muestra
      // en uno mientras se cierra el que la pidió).
      if (!document.querySelector('.modal-back') && previo && document.contains(previo)) previo.focus();
      if (opc.alCerrar) opc.alCerrar();
    };
    const botones = (opc.acciones || []).map((a) => {
      const b = h('button', {
        type: a.tipo === 'primario' || a.tipo === 'peligro' ? 'submit' : 'button',
        class: (a.tipo === 'ghost' ? 'ghost' : a.tipo === 'peligro' ? 'peligro' : '') + (a.clase ? ' ' + a.clase : ''),
      }, a.texto);
      if (a.tipo !== 'primario' && a.tipo !== 'peligro') {
        b.addEventListener('click', () => ejecutar(a));
      }
      a.boton = b;
      return b;
    });
    const principal = (opc.acciones || []).find((a) => a.tipo === 'primario' || a.tipo === 'peligro');
    async function ejecutar(a) {
      if (ocupado) return;
      if (!a.fn) { cerrar(); return; }
      ocupado = true; error.hidden = true;
      botones.forEach((b) => { b.disabled = true; });
      try {
        const r = await a.fn({ cerrar, card });
        if (r !== false) cerrar();
      } catch (e) {
        error.textContent = e && e.message ? e.message : 'No se pudo hacer.';
        error.hidden = false;
      } finally {
        ocupado = false;
        botones.forEach((b) => { b.disabled = false; });
      }
    }
    const form = h('form', { novalidate: true, onsubmit: (ev) => { ev.preventDefault(); if (principal) ejecutar(principal); } },
      h('div', { class: 'modal-cuerpo' }, opc.cuerpo, error),
      h('div', { class: 'modal-acciones' }, botones));
    const card = h('div', { class: 'modal-card' + (opc.ancho ? ' ancho' : ''), role: 'dialog', 'aria-modal': 'true', 'aria-labelledby': idTitulo },
      h('button', { type: 'button', class: 'modal-x', 'aria-label': 'Cerrar', onclick: cerrar }, ic('i-x')),
      h('h2', { class: 'modal-tit', id: idTitulo }, opc.titulo), form);
    fondo = h('div', { class: 'modal-back' }, card);
    fondo.addEventListener('mousedown', (ev) => { if (ev.target === fondo && opc.cerrarAlFondo !== false) cerrar(); });
    fondo.addEventListener('keydown', (ev) => {
      if (ev.key === 'Escape') { ev.preventDefault(); cerrar(); return; }
      if (ev.key !== 'Tab') return;
      const f = [...card.querySelectorAll(FOCALES)].filter((x) => !x.hidden && x.offsetParent !== null);
      if (!f.length) return;
      const primero = f[0]; const ultimo = f[f.length - 1];
      if (ev.shiftKey && document.activeElement === primero) { ev.preventDefault(); ultimo.focus(); }
      else if (!ev.shiftKey && document.activeElement === ultimo) { ev.preventDefault(); primero.focus(); }
    });
    $('#modales').append(fondo);
    const foco = card.querySelector('[data-autofoco]') || card.querySelector('input:not([type=hidden]):not([disabled]), textarea') || (principal && principal.boton) || card.querySelector('.modal-x');
    if (foco) foco.focus();
    return { cerrar, card };
  }

  function confirmar({ titulo, texto, boton, peligro, fn }) {
    return modal({
      titulo,
      cuerpo: [].concat(texto).map((t) => h('p', null, t)),
      acciones: [{ texto: 'Cancelar', tipo: 'ghost' }, { texto: boton, tipo: peligro ? 'peligro' : 'primario', fn }],
    });
  }

  function campo(etiqueta, control, ayuda) {
    const id = 'c-' + (++contadorModales);
    control.id = id;
    return h('div', { class: 'campo' }, h('label', { for: id }, etiqueta), control, ayuda ? h('small', null, ayuda) : null);
  }

  // ---------- tablas con paginador ----------
  const clamp = (v, a, b) => Math.min(b, Math.max(a, v));
  function prefsPag(id) {
    try { const p = JSON.parse(localStorage.getItem('cogo.hall.pag.' + id)); if (p && p.n) return p; } catch (_) { /* nada */ }
    return { n: '25', c: 25 };
  }
  function guardarPag(id, p) { try { localStorage.setItem('cogo.hall.pag.' + id, JSON.stringify(p)); } catch (_) { /* nada */ } }

  // tabla({id, cols:[{k, t, celda(fila), texto(fila), orden(fila), sin}], filas, vacio, filtro, tarjeta})
  // «celda» arma lo que se ve; «texto» es lo que se filtra y se ordena por defecto. Con «tarjeta(fila)» en lugar de
  // una tabla se arma una lista de tarjetas (los agentes), con el mismo filtro y el mismo paginador; las columnas
  // sólo dicen qué texto se filtra.
  function tabla(opc) {
    const st = E.tablas[opc.id] || (E.tablas[opc.id] = { pagina: 1, ord: opc.ordenInicial || null, q: '' });
    const filtrable = opc.filtro !== false && opc.cols.some((c) => c.texto);
    const cabeza = h('tr');
    const cuerpo = opc.tarjeta ? h('div', { class: 'tarjetas' }) : h('tbody');
    const pie = h('div', { class: 'paginador' });
    let caja = null; // la tabla armada: se usa para devolverle el foco al control que se tocó

    function filasVisibles() {
      let f = opc.filas;
      if (st.q) {
        const q = st.q.toLowerCase();
        f = f.filter((r) => opc.cols.some((c) => c.texto && String(c.texto(r)).toLowerCase().includes(q)));
      }
      if (st.ord) {
        const c = opc.cols.find((x) => x.k === st.ord.k);
        if (c) {
          const val = (r) => (c.orden ? c.orden(r) : c.texto ? c.texto(r) : '');
          f = [...f].sort((a, b) => {
            const x = val(a); const y = val(b);
            const r = typeof x === 'number' && typeof y === 'number' ? x - y : String(x).localeCompare(String(y), 'es', { numeric: true });
            return st.ord.dir === 'desc' ? -r : r;
          });
        }
      }
      return f;
    }

    function pintarCabeza() {
      if (opc.tarjeta) return;
      cabeza.replaceChildren(...opc.cols.map((c) => {
        if (c.sin || (!c.texto && !c.orden)) return h('th', { scope: 'col', class: 'sin-orden' }, c.t);
        const activa = st.ord && st.ord.k === c.k;
        const th = h('th', { scope: 'col', 'aria-sort': activa ? (st.ord.dir === 'asc' ? 'ascending' : 'descending') : 'none' });
        th.append(h('button', {
          type: 'button', 'data-marca': 'orden-' + c.k,
          onclick: () => {
            st.ord = activa && st.ord.dir === 'asc' ? { k: c.k, dir: 'desc' } : { k: c.k, dir: 'asc' };
            st.pagina = 1; // al ordenar, vuelve a la primera
            pintar();
          },
        }, c.t, activa ? h('span', { class: 'flecha', 'aria-hidden': 'true' }, st.ord.dir === 'asc' ? '▲' : '▼') : null));
        return th;
      }));
    }

    function pintar() {
      // Cada vuelta rehace los botones de página, el selector y los encabezados: se anota cuál tenía el foco para devolvérselo.
      const activo = document.activeElement;
      const marca = caja && activo && caja.contains(activo) ? activo.dataset.marca : null;
      pintarCabeza();
      const pref = prefsPag(opc.id);
      const todas = filasVisibles();
      const total = todas.length;
      const porPagina = pref.n === 'todas' ? Math.max(total, 1) : pref.n === 'custom' ? clamp(parseInt(pref.c, 10) || 25, 1, 1000) : parseInt(pref.n, 10) || 25;
      const paginas = Math.max(1, Math.ceil(total / porPagina));
      st.pagina = clamp(st.pagina, 1, paginas);
      const desde = (st.pagina - 1) * porPagina;
      const trozo = todas.slice(desde, desde + porPagina);
      const sinFilas = st.q ? 'Nada coincide con lo que escribiste.' : (opc.vacio || 'No hay nada para mostrar.');
      if (!trozo.length) {
        cuerpo.replaceChildren(opc.tarjeta ? h('p', { class: 'tabla-vacia' }, sinFilas) : h('tr', null, h('td', { colspan: opc.cols.length, class: 'tabla-vacia' }, sinFilas)));
      } else if (opc.tarjeta) {
        cuerpo.replaceChildren(...trozo.map((fila) => opc.tarjeta(fila)));
      } else {
        cuerpo.replaceChildren(...trozo.map((fila) => h('tr', null, opc.cols.map((c) => h('td', { class: c.clase || null }, c.celda ? c.celda(fila) : c.texto(fila))))));
      }

      const selector = h('select', {
        'aria-label': 'Filas por página', 'data-marca': 'filas',
        onchange: (ev) => { const p = prefsPag(opc.id); p.n = ev.target.value; guardarPag(opc.id, p); st.pagina = 1; pintar(); },
      }, [['10', '10'], ['25', '25'], ['50', '50'], ['todas', 'Todas'], ['custom', 'Personalizado']].map(([v, t]) => h('option', { value: v, selected: pref.n === v }, t)));
      const personal = pref.n === 'custom' ? h('input', {
        type: 'number', min: '1', max: '1000', 'data-marca': 'custom', value: String(porPagina), 'aria-label': 'Cantidad de filas por página (de 1 a 1000)',
        onchange: (ev) => {
          const p = prefsPag(opc.id); p.n = 'custom'; p.c = clamp(parseInt(ev.target.value, 10) || 25, 1, 1000);
          guardarPag(opc.id, p); st.pagina = 1; pintar();
        },
      }) : null;
      const hasta = Math.min(desde + trozo.length, total);
      const rango = total ? `${desde + 1}–${hasta} de ${total}` : '0 de 0';
      const paso = (texto, etiqueta, destino, apagado, marca) => h('button', {
        type: 'button', 'aria-label': etiqueta, 'data-marca': marca, disabled: apagado, onclick: () => { st.pagina = destino; pintar(); },
      }, texto);
      pie.replaceChildren(...[
        h('label', null, 'Filas por página', selector), personal,
        h('span', { class: 'rango', 'aria-live': 'polite' }, rango),
        h('span', { class: 'pasos' },
          paso('«', 'Primera página', 1, st.pagina <= 1, 'prim'), paso('‹', 'Página anterior', st.pagina - 1, st.pagina <= 1, 'ant'),
          paso('›', 'Página siguiente', st.pagina + 1, st.pagina >= paginas, 'sig'), paso('»', 'Última página', paginas, st.pagina >= paginas, 'ult'))].filter(Boolean));
      if (marca && caja) {
        const vecino = { sig: 'ant', ult: 'ant', ant: 'sig', prim: 'sig' }[marca];
        let el = caja.querySelector(`[data-marca="${marca}"]`);
        if (el && el.disabled && vecino) el = caja.querySelector(`[data-marca="${vecino}"]`); // llegó al borde: el foco sigue en el sentido contrario
        if (!el || el.disabled) el = caja.querySelector('[data-marca="filas"]');
        if (el) el.focus({ preventScroll: true });
      }
    }

    const filtro = filtrable ? h('div', { class: 'tabla-filtro' },
      h('input', {
        type: 'search', placeholder: 'Filtrar', 'aria-label': 'Filtrar la tabla', value: st.q,
        oninput: (ev) => { st.q = ev.target.value; st.pagina = 1; pintar(); }, // al filtrar, vuelve a la primera
      })) : null;
    pintar();
    caja = h('div', { class: 'tabla-caja' }, filtro, opc.tarjeta ? cuerpo : h('div', { class: 'tabla-scroll' }, h('table', { class: 'tabla' }, h('thead', null, cabeza), cuerpo)), pie);
    return caja;
  }

  // ---------- piezas de pantalla ----------
  const ag = (nombre) => h('span', { class: 'ag' }, h('i', { 'aria-hidden': 'true' }, inicial(nombre)), h('span', null, nombre));

  function luzDe(o) {
    if (o.con_problemas) return ['r', 'Con problemas'];
    if (o.prendida) return ['v', 'Prendida'];
    return ['g', 'Apagada'];
  }

  function ventanas(o) {
    const s = o.semaforo;
    const c = (s && s.colores) || {};
    const texto = s ? `Notas: ${c.green || 0} confirmadas, ${c.yellow || 0} sin confirmar, ${c.red || 0} en duda` : 'Todavía no se sabe cómo están sus notas';
    return h('span', { class: 'ventanas', role: 'img', 'aria-label': texto, title: texto },
      h('span', { class: 'v' + (c.green ? ' on' : '') }), h('span', { class: 'a' + (c.yellow ? ' on' : '') }), h('span', { class: 'r' + (c.red ? ' on' : '') }));
  }

  // El número de piso: la personal es el 1; las compartidas, de la más vieja a la más nueva, de ahí para arriba.
  function pisos() {
    const of = (E.yo && E.yo.oficinas) || [];
    const personales = of.filter((o) => o.tipo === 'personal');
    const compartidas = of.filter((o) => o.tipo !== 'personal').sort((a, b) => String(a.creada).localeCompare(String(b.creada)));
    const orden = [...personales, ...compartidas];
    const m = {};
    orden.forEach((o, i) => { m[o.id] = i + 1; });
    return { orden, numero: m };
  }

  function filtradas() {
    const { orden } = pisos();
    const q = E.buscar.trim().toLowerCase();
    if (!q) return orden;
    return orden.filter((o) => [o.nombre, o.id, ...(o.titulares || []).map((t) => t.nombre + ' ' + t.correo)].join(' ').toLowerCase().includes(q));
  }

  function pendientes() {
    const yo = E.yo;
    const lista = [];
    if (yo.aviso_raiz) {
      const mia = (yo.oficinas || []).find((o) => o.tipo === 'personal');
      lista.push(h('div', { class: 'pendiente advertencia', role: 'note' },
        h('div', { class: 'texto' }, h('b', null, 'La llave raíz todavía entra a tu oficina. '),
          'Es la clave de máquina que se configuró en el servidor (COGO_MCP_TOKEN): entra como titular y no se puede limitar. Creá una llave para cada agente (Claude Code, Codex, la sincronización) y después sacá la raíz del servidor.'),
        mia ? h('div', { class: 'botones-p' }, h('button', { type: 'button', class: 'con-icono', 'data-foco': 'aviso-llave', onclick: () => darLlave(mia.id) }, ic('i-dar-llave'), 'Dar una llave')) : null));
    }
    for (const inv of yo.invitaciones || []) {
      lista.push(h('div', { class: 'pendiente' },
        h('div', { class: 'texto' }, h('b', null, inv.por.nombre), ' te invitó a la oficina ', h('b', null, `«${inv.nombre}»`), `. ${fecha(inv.el)}`),
        h('div', { class: 'botones-p' },
          h('button', { type: 'button', 'data-foco': 'inv-si-' + inv.oficina, onclick: () => responderInvitacion(inv, true) }, 'Aceptar'),
          h('button', { type: 'button', class: 'ghost', onclick: () => responderInvitacion(inv, false) }, 'Rechazar'))));
    }
    for (const v of yo.vinculos || []) {
      lista.push(h('div', { class: 'pendiente' },
        h('div', { class: 'texto' }, 'La oficina ', h('b', null, `«${v.de.nombre}»`), ' quiere vincularse con ', h('b', null, `«${v.hacia.nombre}»`), `. Lo propuso ${v.propuesto_por.nombre}.`),
        h('div', { class: 'botones-p' },
          h('button', { type: 'button', onclick: () => responderVinculo(v.id, true) }, 'Aceptar'),
          h('button', { type: 'button', class: 'ghost', onclick: () => responderVinculo(v.id, false) }, 'Rechazar'))));
    }
    for (const c of yo.cerradas || []) {
      lista.push(h('div', { class: 'pendiente' },
        h('div', { class: 'texto' }, 'La oficina ', h('b', null, `«${c.nombre}»`), ` está cerrada. La podés reabrir hasta el ${fecha(c.se_borra_el)}; después se borra para siempre.`),
        h('div', { class: 'botones-p' }, h('button', { type: 'button', 'data-foco': 'reabrir-' + c.id, onclick: () => reabrir(c) }, 'Reabrir'))));
    }
    return lista.length ? h('div', { class: 'pendientes' }, lista) : null;
  }

  // ---------- la vista «Edificio» (en corte) ----------
  function vistaEdificio() {
    const { numero } = pisos();
    const lista = filtradas().sort((a, b) => numero[b.id] - numero[a.id]); // arriba, la de número más alto
    const edificio = h('div', { class: 'edificio', 'aria-label': 'Pisos del edificio' },
      h('div', { class: 'techo', 'aria-hidden': 'true' }, 'COGO'), h('div', { class: 'cornisa', 'aria-hidden': 'true' }));
    for (const o of lista) {
      const [luz, luzTxt] = luzDe(o);
      const sub = h('span', { class: 'sub' }, h('span', { class: 'luz ' + luz, role: 'img', 'aria-label': luzTxt, title: luzTxt }),
        `${tipoTexto(o)} · ${papelTexto(o.papel)}`);
      edificio.append(h('div', { class: 'piso' },
        h('div', { class: 'nro', 'aria-hidden': 'true' }, String(numero[o.id])),
        h('button', {
          type: 'button', class: 'oficina' + (o.tipo !== 'personal' ? ' compartida' : ''), 'data-foco': 'of-' + o.id,
          'aria-pressed': String(o.id === E.id), onclick: (ev) => elegir(o.id, ev.currentTarget.dataset.foco),
        },
        h('span', null, h('span', { class: 'titulo' }, o.nombre), sub), ventanas(o),
        h('span', { class: 'agentes' }, (o.titulares || []).map((t) => ag(t.nombre)), o.n_miembros > (o.titulares || []).length ? h('span', { class: 'chip' }, plural(o.n_miembros, 'persona', 'personas')) : null))));
    }
    if (!lista.length) edificio.append(h('div', { class: 'piso' }, h('div', { class: 'nro', 'aria-hidden': 'true' }, '–'), h('div', { class: 'porteria-caja' }, E.buscar ? 'Ninguna oficina coincide con la búsqueda.' : 'Todavía no tenés oficinas en el edificio.')));
    // La portería, en la planta baja.
    edificio.append(h('div', { class: 'piso porteria' }, h('div', { class: 'nro', 'aria-hidden': 'true' }, 'PB'),
      h('div', { class: 'porteria-caja' }, h('b', null, 'Portería'),
        h('span', null, 'Revisa todo lo que entra: quién es cada llave, a qué oficina va y qué herramientas puede usar.'),
        E.yo.admin ? h('button', { type: 'button', class: 'ghost mini', 'data-foco': 'ver-auditoria', onclick: () => ir('auditoria') }, 'Ver lo que revisó') : null)));
    edificio.append(h('div', { class: 'planta-baja', 'aria-hidden': 'true' }, h('span'), h('span', { class: 'entrada' }), h('span')));
    return h('div', { class: 'calle' },
      h('div', { class: 'encabezado-cogo' }, h('h1', null, 'El edificio'),
        h('p', null, 'Cada piso es una oficina tuya. Abajo, la portería, que revisa todo lo que entra. Arriba, las compartidas, para lo que se trabaja entre varias personas.')),
      pendientes(), edificio, h('div', { class: 'vereda', 'aria-hidden': 'true' }));
  }

  // ---------- la vista «Hall» (directorio) ----------
  function vistaHall() {
    const { numero } = pisos();
    const lista = filtradas().sort((a, b) => numero[b.id] - numero[a.id]);
    const filas = lista.map((o) => h('li', null, h('button', {
      type: 'button', 'data-foco': 'dir-' + o.id, 'aria-pressed': String(o.id === E.id), onclick: (ev) => elegir(o.id, ev.currentTarget.dataset.foco),
    }, h('span', null, o.nombre), h('span', null, 'Piso ' + numero[o.id]))));
    // La portería está en la planta baja: quien administra entra a lo que revisó; el resto la ve en el directorio.
    filas.push(h('li', null, E.yo.admin
      ? h('button', { type: 'button', 'data-foco': 'dir-porteria', onclick: () => ir('auditoria') }, h('span', null, 'Portería'), h('span', null, 'PB'))
      : h('div', { class: 'fija' }, h('span', null, 'Portería'), h('span', null, 'PB'))));
    const directorio = h('ol', null, filas);
    const puertas = lista.map((o) => {
      const [luz, luzTxt] = luzDe(o);
      return h('button', {
        type: 'button', class: 'puerta' + (o.tipo !== 'personal' ? ' compartida' : ''), 'data-foco': 'puerta-' + o.id,
        'aria-pressed': String(o.id === E.id), onclick: (ev) => elegir(o.id, ev.currentTarget.dataset.foco),
      },
      h('span', { class: 'placa' }, h('b', null, o.nombre), h('small', null, `Piso ${numero[o.id]} · ${papelTexto(o.papel)}`)),
      h('span', { class: 'hoja' }, h('span', { class: 'dentro' }, (o.titulares || []).map((t) => ag(t.nombre)))),
      h('span', { class: 'pie-p' }, h('span', null, plural(o.n_miembros, 'persona', 'personas')),
        h('span', { class: 'luces' }, ventanas(o), h('span', { class: 'luz ' + luz, role: 'img', 'aria-label': luzTxt, title: luzTxt }))));
    });
    puertas.push(h('button', { type: 'button', class: 'puerta nueva', 'data-foco': 'puerta-nueva', onclick: abrirOficina },
      h('span', null, ic('i-puerta-mas'), 'Abrir una oficina nueva')));
    return h('div', { class: 'hall' },
      h('div', { class: 'encabezado-cogo' }, h('h1', null, 'El hall'),
        h('p', null, 'El directorio dice en qué piso está cada oficina. Cada puerta muestra quiénes son titulares y cómo están las notas.')),
      pendientes(),
      h('div', { class: 'hall-grid' },
        h('div', { class: 'letrero', role: 'region', 'aria-label': 'Directorio' }, h('h2', null, 'DIRECTORIO'), directorio,
          h('p', { class: 'pie' }, 'Desde acá sólo se ve el nombre, quiénes son titulares y cuántas notas hay de cada color. Lo que dicen las notas queda adentro de cada oficina.')),
        h('div', { class: 'puertas' }, puertas)));
  }

  // ---------- el detalle de una oficina (igual en las dos vistas) ----------
  function detalle() {
    if (!E.id || !E.det) {
      return [h('div', { class: 'vacio-grande' }, (E.yo.oficinas || []).length ? 'Elegí una oficina para ver sus miembros, sus llaves y sus vínculos.' : 'Todavía no estás en ninguna oficina. Abrí una nueva desde la cinta.')];
    }
    const { numero } = pisos();
    const d = E.det; const o = d.oficina; const titular = d.titular;
    const [luz, luzTxt] = luzDe(o);
    const nodos = [];

    nodos.push(h('span', { class: 'tipo' }, `${tipoTexto(o)}${numero[o.id] ? ', piso ' + numero[o.id] : ''}`));
    nodos.push(h('h2', { id: 'detalle-titulo' }, o.nombre,
      titular ? h('button', { type: 'button', class: 'icono-solo', 'aria-label': 'Cambiar el nombre de la oficina', title: 'Cambiar el nombre', 'data-foco': 'renombrar', onclick: renombrar }, ic('i-lapiz')) : null));
    nodos.push(h('p', { class: 'sub' }, `Vos sos ${papelTexto(o.papel).toLowerCase()}. Abierta el ${fecha(o.creada)}. Su dirección es `, h('code', null, `/o/${o.id}/`), '.'));

    // Estado
    nodos.push(h('h3', { class: 'seccion' }, 'Cómo está'));
    const estado = h('div', { class: 'estado-fila' }, h('span', { class: 'luz ' + luz, 'aria-hidden': 'true' }), h('b', null, luzTxt),
      h('span', { class: 'espacio' }),
      o.con_problemas && titular ? h('button', { type: 'button', class: 'mini', 'data-foco': 'reintentar', onclick: reintentar }, 'Volver a intentar') : null);
    nodos.push(estado);
    nodos.push(h('p', { class: 'vacio-d' }, o.con_problemas
      ? 'Se cayó varias veces seguidas y la portería dejó de prenderla. Una titular puede volver a intentar.'
      : o.prendida ? `Último uso: ${hace(o.ultimo_uso)}.` : `Se prende sola cuando alguien la usa. Último uso: ${hace(o.ultimo_uso)}.`));
    if (titular) {
      const caja = h('input', { type: 'checkbox', checked: o.siempre_prendida, 'data-foco': 'siempre', onchange: (ev) => siemprePrendida(ev.target.checked, ev.target) });
      nodos.push(h('label', { class: 'interruptor' }, h('span', { class: 'switch' }, caja, h('span', { class: 'track' })),
        h('span', null, 'Siempre prendida', h('small', null, 'No se apaga por quieta. Gasta memoria del servidor: usala sólo si hace falta.'))));
    } else if (o.siempre_prendida) {
      nodos.push(h('p', { class: 'vacio-d' }, 'Está marcada como siempre prendida.'));
    }

    // Semáforo
    nodos.push(h('h3', { class: 'seccion' }, 'Cómo están sus notas'));
    nodos.push(semaforo(o));

    // Miembros
    nodos.push(h('h3', { class: 'seccion' }, 'Quién está', h('span', { class: 'espacio' }),
      titular && o.tipo === 'compartida' ? h('button', { type: 'button', class: 'mini ghost con-icono', 'data-foco': 'invitar', onclick: invitar }, ic('i-persona-mas'), 'Invitar') : null));
    nodos.push(tabla({
      id: 'miembros', filas: d.miembros, vacio: 'Nadie todavía.',
      cols: [
        { k: 'nombre', t: 'Persona', texto: (m) => `${m.nombre} ${m.correo}`, celda: (m) => h('div', { class: 'quien-c' }, m.nombre, h('small', null, m.correo)) },
        { k: 'papel', t: 'Papel', texto: (m) => papelTexto(m.papel), celda: (m) => h('span', { class: 'chip' + (m.papel === 'titular' ? ' ok' : '') }, papelTexto(m.papel)) },
        { k: 'desde', t: 'Desde', texto: (m) => m.desde, celda: (m) => fecha(m.desde) },
        { k: 'acc', t: 'Acciones', sin: true, clase: 'acciones', celda: (m) => accionesMiembro(m, titular, o) },
      ],
    }));
    if (titular && (d.invitaciones || []).length) {
      nodos.push(h('p', { class: 'vacio-d' }, 'Invitaciones sin responder: ', d.invitaciones.map((i) => `${i.nombre} (${fecha(i.el)})`).join(', '), '.'));
    }
    if (o.tipo === 'compartida') {
      nodos.push(h('p', null, h('button', { type: 'button', class: 'mini ghost peligro-suave', 'data-foco': 'irme', onclick: irme }, 'Irme de esta oficina')));
    }

    // Agentes (las llaves, con lo que se sabe de cada uno)
    const todas = E.llaves && E.llaves.todas;
    nodos.push(h('h3', { class: 'seccion' }, 'Agentes', h('span', { class: 'espacio' }),
      E.llaves ? resumenAgentes(agentesDe(E.llaves.llaves)) : null,
      h('button', { type: 'button', class: 'mini con-icono', 'data-foco': 'dar-llave', onclick: () => darLlave(o.id) }, ic('i-dar-llave'), 'Dar una llave')));
    if (E.llaves) {
      if (!todas) nodos.push(h('p', { class: 'vacio-d' }, 'Ves sólo los agentes de las llaves que creaste vos. Las titulares ven todos.'));
      nodos.push(tabla({
        id: 'agentes', filas: agentesDe(E.llaves.llaves), vacio: 'Esta oficina todavía no tiene agentes. Una llave le da a un agente (Claude Code, Codex…) acceso sólo a esta oficina.',
        tarjeta: (l) => tarjetaAgente(l, o),
        cols: [
          { k: 'nombre', t: 'Agente', texto: (l) => `${l.nombre} ${l.programa_legible || ''} ${l.programa || ''} ${rolTexto(l.rol)} ${l.afuera ? 'de afuera' : ''} ${estadoAgente(l)[1]}` },
        ],
      }));
    }

    // Vínculos
    nodos.push(h('h3', { class: 'seccion' }, 'Vínculos', h('span', { class: 'espacio' }),
      titular ? h('button', { type: 'button', class: 'mini ghost con-icono', 'data-foco': 'vincular', onclick: vincular }, ic('i-vinculo'), 'Vincular') : null));
    if (E.vinculos) {
      nodos.push(tabla({
        id: 'vinculos', filas: E.vinculos.vinculos, vacio: 'No tiene vínculos. Un vínculo es el permiso para que dos oficinas se pidan cosas; no da acceso a las notas de la otra.',
        cols: [
          { k: 'otra', t: 'Oficina', texto: (v) => v.otra.nombre, celda: (v) => h('div', { class: 'quien-c' }, v.otra.nombre, h('small', null, v.lo_propuse_yo_aca ? `la propusimos nosotros (${v.propuesto_por.nombre})` : `la propuso ${v.propuesto_por.nombre}`)) },
          { k: 'estado', t: 'Estado', texto: (v) => estadoVinculo(v.estado)[1], celda: (v) => { const [c, t] = estadoVinculo(v.estado); return h('span', { class: 'chip ' + c }, t); } },
          { k: 'el', t: 'Desde', texto: (v) => v.el, celda: (v) => fecha(v.el) },
          { k: 'acc', t: 'Acciones', sin: true, clase: 'acciones', celda: (v) => [
            v.puede_responder ? h('button', { type: 'button', class: 'mini', onclick: () => responderVinculo(v.id, true) }, 'Aceptar') : null,
            v.puede_responder ? h('button', { type: 'button', class: 'mini ghost', onclick: () => responderVinculo(v.id, false) }, 'Rechazar') : null,
            !v.puede_responder && v.puede_cortar ? h('button', { type: 'button', class: 'mini ghost peligro-suave', onclick: () => cortarVinculo(v) }, v.estado === 'propuesto' ? 'Retirar' : 'Cortar') : null,
          ] },
        ],
      }));
    }

    nodos.push(h('div', { class: 'privado' }, h('b', null, 'Quien administra el edificio no entra a tus oficinas desde acá. '),
      'Ve el nombre, el tipo, quiénes son titulares, cuántas personas hay y cuánto pesa cada una. No ve lo que hay adentro.'));

    // Cerrar
    if (titular) {
      const cierre = d.cierre;
      const zona = h('div', { class: 'zona-peligro' });
      if (o.tipo === 'personal') {
        zona.append(h('p', null, 'Tu oficina personal no se cierra mientras estés en el edificio.'));
      } else {
        if (cierre) {
          zona.append(h('p', null, `Hay un pedido de cierre de ${cierre.por.nombre}: confirmaron ${cierre.confirmaron.length}. Falta que confirmen todas las titulares antes del ${fecha(cierre.vence)}.`));
        }
        zona.append(h('button', { type: 'button', class: 'ghost peligro-suave con-icono', 'data-foco': 'cerrar', onclick: cerrarOficina, disabled: !!(cierre && cierre.yo_confirme) },
          ic('i-puerta'), cierre && cierre.yo_confirme ? 'Ya confirmaste el cierre' : 'Cerrar la oficina'));
      }
      nodos.push(zona);
    }
    return nodos;
  }

  // Los agentes son las llaves que no están revocadas, de la que se usó hace menos a la que nunca se usó.
  function agentesDe(llaves) {
    return llaves.filter((l) => !l.revocada_el).sort((a, b) => (b.ultimo_uso || '').localeCompare(a.ultimo_uso || '') || a.nombre.localeCompare(b.nombre, 'es'));
  }
  const rolTexto = (r) => (r === 'secretaria' ? 'secretaria' : r === 'experto' ? 'experto' : 'sin rol');
  // estadoAgente: [color de la luz, texto corto] según lo que dice la portería.
  function estadoAgente(l) {
    if (l.estado === 'activo') return ['v', l.escribiendo ? 'activo · escribiendo' : 'activo · leyendo'];
    if (l.estado === 'reciente') return ['a', 'reciente'];
    if (l.estado === 'dormido') return ['g', 'dormido'];
    return ['g', 'nunca entró'];
  }
  // «3 activos · 1 reciente · 2 dormidos · 1 nunca entró», sin los que valen 0.
  function resumenAgentes(ags) {
    const n = { activo: 0, reciente: 0, dormido: 0, nunca: 0 };
    for (const l of ags) n[l.estado in n ? l.estado : 'nunca']++;
    const partes = [];
    if (n.activo) partes.push(plural(n.activo, 'activo', 'activos'));
    if (n.reciente) partes.push(plural(n.reciente, 'reciente', 'recientes'));
    if (n.dormido) partes.push(plural(n.dormido, 'dormido', 'dormidos'));
    if (n.nunca) partes.push(plural(n.nunca, 'nunca entró', 'nunca entraron'));
    return partes.length ? h('span', { class: 'resumen-agentes', 'aria-live': 'polite' }, partes.join(' · ')) : null;
  }
  const programaDe = (l) => (l.programa ? l.programa_legible : 'programa desconocido');
  const vencimientoDe = (l) => (l.vence ? `vence el ${fecha(l.vence)}` : 'no vence');
  const alcanceCorto = (l) => (l.alcance.length ? plural(l.alcance.length, 'herramienta', 'herramientas') : 'todas');
  // El enlace al visor de la oficina, en Encargos, filtrado por este agente.
  const enlaceEncargos = (o, l) => `/o/${encodeURIComponent(o.id)}/#encargos?agente=token:${encodeURIComponent(l.nombre)}`;

  function tarjetaAgente(l, o) {
    const [luz, estadoTxt] = estadoAgente(l);
    const vencida = estadoLlave(l)[1] === 'Vencida';
    return h('article', { class: 'tarjeta-agente' + (l.estado === 'activo' ? ' activa' : '') },
      h('div', { class: 'ta-cab' },
        h('span', { class: 'ta-prog', 'aria-hidden': 'true' }, inicial(l.programa ? l.programa_legible : '?')),
        h('div', { class: 'ta-nombres' },
          h('button', { type: 'button', class: 'ta-abrir', 'aria-label': `Ver el agente ${l.nombre}`, onclick: () => abrirAgente(l, o) }, l.nombre),
          h('span', { class: 'ta-programa' }, programaDe(l)))),
      h('div', { class: 'ta-etiquetas' },
        h('span', { class: 'chip' + (l.rol ? ' ok' : '') }, rolTexto(l.rol)),
        l.afuera ? h('span', { class: 'chip aviso' }, 'de afuera') : null,
        vencida ? h('span', { class: 'chip mal' }, 'vencida') : null),
      h('div', { class: 'ta-estado' }, h('span', { class: 'luz ' + luz, 'aria-hidden': 'true' }),
        h('span', null, estadoTxt, l.ultimo_uso ? ` · ${hace(l.ultimo_uso)}` : '')),
      l.ultima_herramienta ? h('div', { class: 'ta-linea' }, 'última: ', h('b', null, l.ultima_herramienta)) : null,
      h('div', { class: 'ta-linea' }, `${alcanceCorto(l)} · ${vencimientoDe(l)}`),
      h('a', { class: 'ta-enlace', href: enlaceEncargos(o, l) }, 'Ver sus encargos'));
  }

  // El modal de un agente: todo lo de su llave y, para las titulares, rol, de la casa o de afuera, alcance y revocar.
  async function abrirAgente(l, o) {
    const titular = esTitular();
    const fila = (t, v) => h('div', { class: 'ficha-fila' }, h('dt', null, t), h('dd', null, v));
    const [, estadoTxt] = estadoAgente(l);
    const ficha = h('dl', { class: 'ficha' },
      fila('Programa', l.programa ? `${l.programa_legible} (${l.programa})` : 'programa desconocido'),
      fila('Estado', `${estadoTxt}${l.ultimo_uso ? ` · último uso ${fechaHora(l.ultimo_uso)}` : ''}`),
      fila('Última herramienta', l.ultima_herramienta || '—'),
      fila('La creó', `${l.creador_nombre}, el ${fecha(l.creada)}`),
      fila('Permisos', permisos(l)),
      fila('Vence', l.vence ? fecha(l.vence) : 'Nunca'),
      fila('Rol', rolTexto(l.rol)),
      fila('Origen', l.afuera ? 'De afuera: lo que verifica no llega a verde' : 'De la casa'));
    const acciones = [{ texto: titular ? 'Cancelar' : 'Cerrar', tipo: titular ? 'ghost' : 'primario' }];
    const cuerpo = [ficha];
    if (l.puede_revocar) acciones.unshift({ texto: 'Revocar la llave', tipo: 'ghost', clase: 'peligro-suave', fn: () => { revocar(l); } });
    if (titular) {
      if (!(await cargarHerramientas())) return;
      const rol = h('select', null, [['', 'Sin rol'], ['secretaria', 'Secretaria'], ['experto', 'Experto']].map(([v, t]) => h('option', { value: v, selected: l.rol === v }, t)));
      const deLaCasa = h('input', { type: 'checkbox', checked: !l.afuera });
      const alc = controlAlcance(l.alcance);
      cuerpo.push(h('hr', { class: 'ficha-corte' }),
        campo('Rol', rol, 'La secretaria decide qué se pide y a quién; el experto hace lo que se le encarga. Sin rol, puede pedir (con el OK de una titular) y tomar lo que se le manda por su nombre o a «cualquiera».'),
        h('label', { class: 'tilde campo' }, deLaCasa, h('span', null, 'Es de la casa', h('small', null, 'Si no, es de afuera: el agente de otra persona o de otro servidor, y lo que verifica no llega a verde.'))),
        alc.nodo);
      acciones.push({
        texto: 'Guardar', tipo: 'primario',
        fn: async () => {
          await api('PATCH', `oficinas/${o.id}/llaves/${l.id}`, { rol: rol.value, afuera: !deLaCasa.checked, alcance: alc.valor() });
          await recargar();
          avisar(`Guardaste los cambios de «${l.nombre}».`);
        },
      });
    }
    modal({ titulo: `Agente «${l.nombre}»`, ancho: true, cuerpo, acciones });
  }

  const permisos = (l) => `${l.solo_lectura ? 'Sólo lectura' : 'Lee y escribe'} · ${l.alcance.length ? plural(l.alcance.length, 'herramienta', 'herramientas') : 'todas las herramientas'}`;
  function estadoLlave(l) {
    if (l.revocada_el) return ['mal', 'Revocada'];
    if (l.vence && hoyDia() > l.vence) return ['mal', 'Vencida'];
    if (l.vence) {
      const dias = Math.round((new Date(l.vence + 'T00:00:00Z') - new Date(hoyDia() + 'T00:00:00Z')) / 86400000);
      if (dias <= 14) return ['aviso', 'Vence pronto'];
    }
    return ['ok', 'Activa'];
  }
  function estadoVinculo(e) {
    return { propuesto: ['aviso', 'Esperando respuesta'], activo: ['ok', 'Activo'], rechazado: ['', 'Rechazado'], cortado: ['', 'Cortado'] }[e] || ['', e];
  }

  function accionesMiembro(m, titular, o) {
    if (!titular || o.tipo !== 'compartida' || m.correo === E.yo.correo) return null;
    return [
      h('button', { type: 'button', class: 'mini ghost', onclick: () => cambiarPapel(m) }, m.papel === 'titular' ? 'Pasar a miembro' : 'Hacer titular'),
      h('button', { type: 'button', class: 'mini ghost peligro-suave', onclick: () => sacar(m) }, 'Sacar'),
    ];
  }

  function semaforo(o) {
    const s = o.semaforo;
    if (!s) return h('p', { class: 'vacio-d' }, o.prendida ? 'Todavía no contestó.' : 'Sin datos todavía: la oficina está apagada y no se la prende sólo para mirar.');
    const c = s.colores || {};
    const total = Math.max(s.total || 0, 1);
    const trozos = [['v', c.green || 0, 'Confirmadas'], ['a', c.yellow || 0, 'Sin confirmar'], ['r', c.red || 0, 'En duda'], ['g', c.ungraded || 0, 'Sin evaluar']];
    const tira = h('div', { class: 'tira', role: 'img', 'aria-label': trozos.map(([, n, t]) => `${t}: ${n}`).join(', ') });
    for (const [k, n] of trozos) { const i = h('i', { class: k }); i.style.width = (100 * n / total) + '%'; tira.append(i); }
    return h('div', { class: 'sem' }, tira,
      h('div', { class: 'leyenda' }, trozos.map(([k, n, t]) => h('span', null, h('span', { class: 'luz ' + k }), `${t}: ${n}`))),
      h('p', { class: 'vacio-d' }, `${plural(s.total || 0, 'nota', 'notas')}. ${o.prendida ? 'Visto ahora.' : `La oficina está apagada: es lo último que se vio, ${hace(s.visto)}.`}`));
  }

  // ---------- acciones ----------
  // hacer corre una acción, recarga y avisa; un error se muestra como aviso.
  async function hacer(fn, ok) {
    try { await fn(); await recargar(); if (ok) avisar(ok); } catch (e) { if (e.estado !== 401) avisar(e.message, 'mal'); }
  }

  async function elegir(id, foco) {
    E.id = id; E.det = null; E.llaves = null; E.vinculos = null;
    for (const t of ['miembros', 'agentes', 'vinculos']) delete E.tablas[t]; // el filtro de una oficina no sigue en la otra
    ponerHash();
    await cargarDetalle();
    pintar(foco || `of-${id}`);
    const lado = $('#detalle');
    if (lado && window.matchMedia('(max-width: 1020px)').matches) { lado.scrollIntoView({ block: 'start' }); lado.focus({ preventScroll: true }); }
  }

  function abrirOficina() {
    const nombre = h('input', { type: 'text', maxlength: '80', autocomplete: 'off', 'data-autofoco': '' });
    modal({
      titulo: 'Abrir una oficina nueva',
      cuerpo: [h('p', null, 'Una oficina compartida es un lugar para trabajar entre varias personas. Vos quedás como titular y después invitás a quien quieras.'),
        campo('Nombre de la oficina', nombre, 'Por ejemplo: Casa, Taller, Proyecto Sol.')],
      acciones: [{ texto: 'Cancelar', tipo: 'ghost' }, {
        texto: 'Abrir la oficina', tipo: 'primario',
        fn: async () => {
          const o = await api('POST', 'oficinas', { nombre: nombre.value });
          await cargarYo(); E.solapa = 'oficinas'; E.id = o.id; ponerHash(); await cargarDetalle(); pintar('of-' + o.id);
          avisar(`Abriste la oficina «${o.nombre}».`);
        },
      }],
    });
  }

  function renombrar() {
    const nombre = h('input', { type: 'text', maxlength: '80', value: E.det.oficina.nombre, autocomplete: 'off', 'data-autofoco': '' });
    modal({
      titulo: 'Cambiar el nombre', cuerpo: [campo('Nombre de la oficina', nombre, 'La dirección no cambia.')],
      acciones: [{ texto: 'Cancelar', tipo: 'ghost' }, {
        texto: 'Guardar', tipo: 'primario',
        fn: async () => { await api('PATCH', 'oficinas/' + E.id, { nombre: nombre.value }); await recargar(); avisar('Listo, cambió el nombre.'); },
      }],
    });
  }

  function invitar() {
    const correo = h('input', { type: 'email', autocomplete: 'off', placeholder: 'nombre@ejemplo.com', 'data-autofoco': '' });
    modal({
      titulo: 'Invitar a la oficina',
      cuerpo: [h('p', null, 'La persona tiene que estar en el edificio. Le va a aparecer la invitación en su hall y entra como miembro cuando la acepta.'),
        campo('Correo de la persona', correo)],
      acciones: [{ texto: 'Cancelar', tipo: 'ghost' }, {
        texto: 'Invitar', tipo: 'primario',
        fn: async () => { await api('POST', `oficinas/${E.id}/invitar`, { correo: correo.value }); await recargar(); avisar('Invitación enviada.'); },
      }],
    });
  }

  function sacar(m) {
    confirmar({
      titulo: `Sacar a ${m.nombre}`,
      texto: [`${m.nombre} (${m.correo}) deja de estar en esta oficina.`, 'Las llaves que creó en esta oficina se revocan.'],
      boton: 'Sacar de la oficina', peligro: true,
      fn: async () => { await api('POST', `oficinas/${E.id}/sacar`, { correo: m.correo }); await recargar(); avisar(`${m.nombre} ya no está en la oficina.`); },
    });
  }

  function cambiarPapel(m) {
    const nuevo = m.papel === 'titular' ? 'miembro' : 'titular';
    hacer(() => api('POST', `oficinas/${E.id}/papel`, { correo: m.correo, papel: nuevo }), `${m.nombre} ahora es ${nuevo}.`);
  }

  function irme() {
    const nombre = E.det.oficina.nombre;
    confirmar({
      titulo: 'Irte de la oficina',
      texto: [`Vas a dejar la oficina «${nombre}». Las llaves que creaste ahí se revocan.`,
        E.det.miembros.length <= 1
          ? 'Sos la única persona de esta oficina: si te vas, la oficina se cierra. Sus notas se guardan 30 días y desde el hall la podés reabrir; pasado ese tiempo se borra para siempre.'
          : 'Si sos la única titular y hay más gente, primero nombrá a otra titular.'],
      boton: 'Irme', peligro: true,
      fn: async () => { await api('POST', `oficinas/${E.id}/irse`, {}); E.id = null; E.det = null; ponerHash(); await recargar(); avisar(`Te fuiste de «${nombre}».`); },
    });
  }

  function cerrarOficina() {
    const nombre = E.det.oficina.nombre;
    confirmar({
      titulo: 'Cerrar la oficina',
      texto: [`Vas a cerrar «${nombre}».`,
        'Se apaga, se revocan todas sus llaves y se cortan sus vínculos. Sus notas se guardan 30 días: durante ese tiempo cualquiera de sus titulares la puede reabrir desde el hall. Pasados los 30 días se borra para siempre.',
        'Si tiene más de una titular, el cierre se hace cuando confirman todas.'],
      boton: 'Cerrar la oficina', peligro: true,
      fn: async () => {
        const r = await api('POST', `oficinas/${E.id}/cerrar`, {});
        if (r.cerrada) { E.id = null; E.det = null; ponerHash(); }
        await recargar();
        avisar(r.cerrada ? 'Se cerró la oficina. La podés reabrir durante 30 días.' : 'Tu confirmación quedó anotada. Falta que confirmen las otras titulares.');
      },
    });
  }

  function reabrir(c) { hacer(() => api('POST', `oficinas/${c.id}/reabrir`, {}), `Reabriste «${c.nombre}». Sus llaves siguen revocadas: creá las nuevas.`); }

  function responderInvitacion(inv, acepta) {
    hacer(async () => {
      await api('POST', `oficinas/${inv.oficina}/responder`, { acepta });
      if (acepta) { E.id = inv.oficina; ponerHash(); }
    }, acepta ? `Entraste a «${inv.nombre}».` : 'Rechazaste la invitación.');
  }

  function responderVinculo(id, acepta) { hacer(() => api('POST', `vinculos/${id}/responder`, { acepta }), acepta ? 'Aceptaste el vínculo.' : 'Rechazaste el vínculo.'); }

  function cortarVinculo(v) {
    confirmar({
      titulo: v.estado === 'propuesto' ? 'Retirar el vínculo' : 'Cortar el vínculo',
      texto: [`Las oficinas dejan de poder pedirse cosas con «${v.otra.nombre}».`, 'Para volver a vincularlas hay que proponerlo de nuevo.'],
      boton: v.estado === 'propuesto' ? 'Retirar' : 'Cortar', peligro: true,
      fn: async () => { await api('POST', `vinculos/${v.id}/cortar`, {}); await recargar(); avisar('Listo.'); },
    });
  }

  function vincular() {
    const hacia = h('input', { type: 'text', autocomplete: 'off', placeholder: 'por ejemplo: casa', 'data-autofoco': '' });
    modal({
      titulo: 'Vincular con otra oficina',
      cuerpo: [h('p', null, 'Un vínculo es el permiso para que las dos oficinas se pidan cosas. No da acceso a las notas de la otra. La titular de la otra oficina tiene que aceptarlo.'),
        campo('Dirección de la otra oficina', hacia, 'Es el nombre corto que aparece en su dirección, después de /o/. Pedíselo a su titular.')],
      acciones: [{ texto: 'Cancelar', tipo: 'ghost' }, {
        texto: 'Proponer el vínculo', tipo: 'primario',
        fn: async () => { await api('POST', `oficinas/${E.id}/vinculos`, { hacia: hacia.value.trim().toLowerCase() }); await recargar(); avisar('Le propusiste el vínculo.'); },
      }],
    });
  }

  async function siemprePrendida(si, caja) {
    caja.disabled = true;
    try {
      await api('POST', `oficinas/${E.id}/siempre-prendida`, { si });
      await recargar();
      avisar(si ? 'Quedó siempre prendida.' : 'Ya no está siempre prendida.');
    } catch (e) { caja.checked = !si; caja.disabled = false; avisar(e.message, 'mal'); }
  }

  function reintentar() { hacer(() => api('POST', `oficinas/${E.id}/reintentar`, {}), 'Listo: se vuelve a intentar con el próximo pedido.'); }

  function revocar(l) {
    confirmar({
      titulo: 'Revocar la llave',
      texto: [`La llave «${l.nombre}» deja de entrar ahora mismo. No se puede deshacer.`, 'Deja de figurar entre los agentes y su nombre no se puede volver a usar en esta oficina.'],
      boton: 'Revocar la llave', peligro: true,
      fn: async () => { await api('POST', `llaves/${l.id}/revocar`, {}); await recargar(); avisar(`Revocaste la llave «${l.nombre}».`); },
    });
  }

  async function cargarHerramientas() {
    if (E.herramientas) return true;
    try { E.herramientas = (await api('GET', 'herramientas')).herramientas; return true; } catch (e) { avisar(e.message, 'mal'); return false; }
  }

  // controlAlcance arma «todas» o «sólo las que elija» con la lista de herramientas; «inicial» son las ya elegidas.
  function controlAlcance(inicial) {
    const nombreGrupo = 'alcance-' + (++contadorModales);
    const sel = new Set(inicial || []);
    const todas = h('input', { type: 'radio', name: nombreGrupo, checked: sel.size === 0 });
    const algunas = h('input', { type: 'radio', name: nombreGrupo, checked: sel.size > 0 });
    const marcas = [];
    const lista = h('div', { class: 'alcance-lista', role: 'group', 'aria-label': 'Herramientas permitidas' });
    for (const [grupo, escribe] of [['Para leer', false], ['Para escribir', true]]) {
      const delGrupo = E.herramientas.filter((x) => x.escribe === escribe);
      if (!delGrupo.length) continue;
      lista.append(h('div', { class: 'alcance-grupo' }, grupo));
      for (const hr of delGrupo) {
        const c = h('input', { type: 'checkbox', value: hr.nombre, disabled: sel.size === 0, checked: sel.has(hr.nombre) });
        marcas.push(c);
        lista.append(h('label', { class: 'tilde' }, c, hr.nombre));
      }
    }
    const sincronizar = () => marcas.forEach((c) => { c.disabled = !algunas.checked; });
    todas.addEventListener('change', sincronizar); algunas.addEventListener('change', sincronizar);
    return {
      nodo: h('fieldset', null, h('legend', null, 'Qué herramientas puede usar'),
        h('label', { class: 'tilde' }, todas, 'Todas'), h('label', { class: 'tilde' }, algunas, 'Sólo las que elija'), lista),
      valor() {
        const alcance = algunas.checked ? marcas.filter((c) => c.checked).map((c) => c.value) : [];
        if (algunas.checked && !alcance.length) throw new Error('Elegí al menos una herramienta, o dejá «Todas».');
        return alcance;
      },
    };
  }

  async function darLlave(idOficina) {
    if (!(await cargarHerramientas())) return;
    const nombre = h('input', { type: 'text', maxlength: '60', autocomplete: 'off', placeholder: 'por ejemplo: claude-code', 'data-autofoco': '' });
    const vence = h('input', { type: 'date', min: hoyDia() });
    const lectura = h('input', { type: 'checkbox' });
    const alc = controlAlcance([]);
    const miOficina = (E.yo.oficinas || []).find((x) => x.id === idOficina) || {};
    const ofi = miOficina.nombre || idOficina;
    // El rol y «de la casa» los elige sólo una titular: la llave de un miembro nace sin rol y de afuera.
    const titular = miOficina.papel === 'titular';
    const rol = h('select', null, [['', 'Sin rol'], ['secretaria', 'Secretaria'], ['experto', 'Experto']].map(([v, t]) => h('option', { value: v }, t)));
    const deLaCasa = h('input', { type: 'checkbox' });
    modal({
      titulo: 'Dar una llave', ancho: true,
      cuerpo: [h('p', null, `La llave le da a un agente acceso a «${ofi}» y a ninguna otra oficina. Vas a ver el secreto una sola vez.`),
        campo('Nombre de la llave', nombre, 'Dice quién la usa. En una oficina no se repite, ni siquiera si la llave se revoca.'),
        titular ? campo('Rol', rol, 'Sin rol, por defecto. Podés cambiarlo después desde el agente.') : null,
        titular ? h('label', { class: 'tilde campo' }, deLaCasa, h('span', null, 'Es de la casa', h('small', null, 'Sin marcar, es de afuera: el agente de otra persona o de otro servidor, y lo que verifica no llega a verde.'))) : null,
        campo('Vence el', vence, 'Si lo dejás vacío, no vence.'),
        h('label', { class: 'tilde campo' }, lectura, h('span', null, 'Sólo lectura', h('small', null, 'El agente puede consultar pero no escribir ni borrar.'))),
        alc.nodo],
      acciones: [{ texto: 'Cancelar', tipo: 'ghost' }, {
        texto: 'Crear la llave', tipo: 'primario',
        fn: async () => {
          const cuerpo = { nombre: nombre.value, vence: vence.value, solo_lectura: lectura.checked, alcance: alc.valor() };
          if (titular) { cuerpo.rol = rol.value; cuerpo.afuera = !deLaCasa.checked; }
          const r = await api('POST', `oficinas/${idOficina}/llaves`, cuerpo);
          mostrarSecreto(r, ofi);
          recargar().catch(() => {});
        },
      }],
    });
  }

  // El secreto se ve una sola vez: sale de la respuesta del POST y de ningún otro lado.
  function mostrarSecreto(r, ofi) {
    const campoSecreto = h('input', { type: 'password', readonly: true, value: r.secreto, 'aria-label': 'Secreto de la llave', autocomplete: 'off', spellcheck: 'false', 'data-autofoco': '' });
    const ojo = h('button', { type: 'button', 'aria-label': 'Mostrar el secreto', 'aria-pressed': 'false', title: 'Mostrar u ocultar' }, ic('i-ojo'));
    ojo.addEventListener('click', () => {
      const ver = campoSecreto.type === 'password';
      campoSecreto.type = ver ? 'text' : 'password';
      ojo.setAttribute('aria-pressed', String(ver));
      ojo.setAttribute('aria-label', ver ? 'Ocultar el secreto' : 'Mostrar el secreto');
      ojo.replaceChildren(ic(ver ? 'i-ojo-tachado' : 'i-ojo'));
    });
    const copiar = h('button', { type: 'button', 'aria-label': 'Copiar el secreto' }, ic('i-copiar'), 'Copiar');
    copiar.addEventListener('click', async () => {
      let ok = false;
      try { await navigator.clipboard.writeText(r.secreto); ok = true; } catch (_) {
        const tipo = campoSecreto.type; campoSecreto.type = 'text'; campoSecreto.select();
        try { ok = document.execCommand('copy'); } catch (_e) { ok = false; }
        campoSecreto.type = tipo;
      }
      avisar(ok ? 'Copiado.' : 'No se pudo copiar: mostralo y copialo a mano.', ok ? undefined : 'mal');
    });
    modal({
      titulo: `Llave «${r.llave.nombre}» creada`, cerrarAlFondo: false,
      alCerrar: () => {
        campoSecreto.value = ''; r.secreto = '';
        const b = document.querySelector('[data-foco="dar-llave"]');
        if (b) b.focus();
      },
      cuerpo: [h('p', { class: 'aviso-unica' }, 'No se vuelve a mostrar.'),
        h('p', null, `Copiala ahora y guardala donde la vaya a usar el agente. Sólo entra a «${ofi}»${r.llave.solo_lectura ? ', en sólo lectura' : ''}. Si la perdés, revocá esta y creá otra.`),
        h('div', { class: 'secreto-caja' }, campoSecreto, ojo, copiar)],
      acciones: [{ texto: 'Ya la guardé', tipo: 'primario' }],
    });
  }

  // ---------- administración ----------
  function agregarPersona() {
    const correo = h('input', { type: 'email', autocomplete: 'off', placeholder: 'nombre@ejemplo.com', 'data-autofoco': '' });
    const nombre = h('input', { type: 'text', maxlength: '60', autocomplete: 'off' });
    modal({
      titulo: 'Agregar una persona al edificio',
      cuerpo: [h('p', null, 'Entra al edificio con su cuenta de Lockatus y se le crea su oficina personal.'), campo('Correo', correo), campo('Nombre', nombre, 'Opcional: si lo dejás vacío se usa la primera parte del correo.')],
      acciones: [{ texto: 'Cancelar', tipo: 'ghost' }, {
        texto: 'Agregar', tipo: 'primario',
        fn: async () => { await api('POST', 'personas', { correo: correo.value, nombre: nombre.value }); await recargar(); avisar('Listo, ya es parte del edificio.'); },
      }],
    });
  }

  function sacarPersona(p) {
    confirmar({
      titulo: `Sacar a ${p.nombre} del edificio`,
      texto: [`${p.nombre} (${p.correo}) deja de poder entrar.`, 'Se cierra su oficina personal (se guarda 30 días), se revocan sus llaves y sale de las oficinas compartidas. Si era la única titular de una compartida, pasa a serlo el miembro más antiguo.'],
      boton: 'Sacar del edificio', peligro: true,
      fn: async () => { await api('DELETE', 'personas/' + encodeURIComponent(p.correo)); await recargar(); avisar(`${p.nombre} ya no está en el edificio.`); },
    });
  }

  function siempreAdmin(o, si) {
    hacer(() => api('POST', `oficinas/${o.id}/siempre-prendida`, { si }), si ? 'Quedó siempre prendida.' : 'Ya no está siempre prendida.');
  }

  const QUE = {
    'persona.agregar': 'Agregó a una persona', 'persona.sacar': 'Sacó a una persona del edificio',
    'oficina.abrir': 'Abrió una oficina', 'oficina.migrar': 'Pasó el COGO de antes a una oficina', 'oficina.renombrar': 'Le cambió el nombre a la oficina',
    'oficina.invitar': 'Invitó a alguien', 'invitacion.aceptar': 'Aceptó una invitación', 'invitacion.rechazar': 'Rechazó una invitación',
    'oficina.papel': 'Cambió un papel', 'oficina.sacar-miembro': 'Sacó a alguien de la oficina', 'oficina.titular-por-salida': 'Pasó a ser titular porque se fue la anterior',
    'oficina.irse': 'Se fue de la oficina', 'oficina.pedir-cierre': 'Confirmó el cierre', 'oficina.cerrar': 'Cerró la oficina', 'oficina.reabrir': 'Reabrió la oficina',
    'oficina.borrar': 'Borró la oficina para siempre', 'oficina.vence-pedido-cierre': 'Venció un pedido de cierre', 'oficina.siempre-prendida': 'Cambió «siempre prendida»',
    'llave.crear': 'Creó una llave', 'llave.migrar': 'Pasó una llave del COGO de antes', 'llave.revocar': 'Revocó una llave', 'llave.rol': 'Cambió el rol de una llave', 'llave.afuera': 'Cambió si una llave es de la casa o de afuera', 'llave.alcance': 'Cambió las herramientas de una llave', 'llave.herramienta-rechazada': 'Una llave pidió una herramienta que no tiene',
    'vinculo.proponer': 'Propuso un vínculo', 'vinculo.aceptar': 'Aceptó un vínculo', 'vinculo.rechazar': 'Rechazó un vínculo', 'vinculo.cortar': 'Cortó un vínculo',
  };
  const queTexto = (c) => QUE[c] || (c.startsWith('hall.raiz.') ? 'La llave raíz hizo algo desde el hall' : c);

  function pantallaAdmin() {
    const k = E.solapa;
    const datos = E.admin[k];
    const titulos = {
      personas: ['Las personas', 'Quién puede entrar al edificio. Quien administra por COGO_ADMINS se saca desde EasyPanel.'],
      todas: ['Todas las oficinas', 'De cada una se ve el nombre, el tipo, quiénes son titulares, cuántas personas hay, cuánto pesa y cómo está. No se ve lo que hay adentro.'],
      vinculos: ['Todos los vínculos', 'Quién se relaciona con quién. Es información sensible: sólo la ve quien administra.'],
      auditoria: ['La auditoría de la portería', 'Lo último que pasó en el edificio, lo más nuevo primero. Nunca lleva contenido de notas ni secretos.'],
      cerradas: ['Oficinas cerradas', 'Se guardan 30 días: en ese tiempo cualquiera de sus titulares la puede reabrir. Después se borran para siempre.'],
    }[k];
    const cabecera = h('div', { class: 'encabezado-cogo' }, h('h1', null, titulos[0]), h('p', null, titulos[1]));
    let cuerpo;
    if (!datos) cuerpo = h('p', { class: 'vacio-d' }, 'Cargando…');
    else if (k === 'personas') {
      cuerpo = tabla({
        id: 'personas', filas: datos.personas, vacio: 'Todavía no hay personas.',
        cols: [
          { k: 'nombre', t: 'Persona', texto: (p) => `${p.nombre} ${p.correo}`, celda: (p) => h('div', { class: 'quien-c' }, p.nombre, h('small', null, p.correo)) },
          { k: 'rol', t: 'Rol', texto: (p) => (p.admin ? 'Administra' : 'Persona'), celda: (p) => h('span', { class: 'chip' + (p.admin ? ' ok' : '') }, p.admin ? 'Administra' : 'Persona') },
          { k: 'oficina', t: 'Su oficina', texto: (p) => p.oficina || '', celda: (p) => (p.oficina ? h('code', null, p.oficina) : '—') },
          { k: 'alta', t: 'Alta', texto: (p) => p.alta || '', celda: (p) => (p.alta ? fecha(p.alta) : '—') },
          { k: 'acc', t: 'Acciones', sin: true, clase: 'acciones', celda: (p) => (p.admin ? null : h('button', { type: 'button', class: 'mini ghost peligro-suave', onclick: () => sacarPersona(p) }, 'Sacar del edificio')) },
        ],
      });
    } else if (k === 'todas') {
      cuerpo = tabla({
        id: 'oficinas-admin', filas: datos.oficinas, vacio: 'No hay oficinas.',
        cols: [
          { k: 'nombre', t: 'Oficina', texto: (o) => `${o.nombre} ${o.id}`, celda: (o) => h('div', { class: 'quien-c' }, o.nombre, h('small', null, `/o/${o.id}/`)) },
          { k: 'tipo', t: 'Tipo', texto: (o) => o.tipo, celda: (o) => (o.tipo === 'personal' ? 'Personal' : 'Compartida') },
          { k: 'tit', t: 'Titulares', texto: (o) => o.titulares.map((t) => t.nombre + ' ' + t.correo).join(' '), celda: (o) => o.titulares.map((t) => t.nombre).join(', ') },
          { k: 'n', t: 'Personas', orden: (o) => o.n_miembros, texto: (o) => String(o.n_miembros), celda: (o) => String(o.n_miembros) },
          { k: 'tam', t: 'Tamaño', orden: (o) => o.tamano_bytes, celda: (o) => bytes(o.tamano_bytes) },
          { k: 'est', t: 'Estado', texto: (o) => luzDe(o)[1], celda: (o) => { const [l, t] = luzDe(o); return h('span', { class: 'estado-fila' }, h('span', { class: 'luz ' + l }), t); } },
          { k: 'uso', t: 'Último uso', texto: (o) => o.ultimo_uso || '', celda: (o) => hace(o.ultimo_uso) },
          { k: 'acc', t: 'Acciones', sin: true, clase: 'acciones', celda: (o) => [
            o.con_problemas ? h('button', { type: 'button', class: 'mini', onclick: () => hacer(() => api('POST', `oficinas/${o.id}/reintentar`, {}), 'Se vuelve a intentar con el próximo pedido.') }, 'Volver a intentar') : null,
            h('button', { type: 'button', class: 'mini ghost', onclick: () => siempreAdmin(o, !o.siempre_prendida) }, o.siempre_prendida ? 'Dejar de mantenerla prendida' : 'Mantener prendida'),
          ] },
        ],
      });
    } else if (k === 'vinculos') {
      cuerpo = tabla({
        id: 'vinculos-admin', filas: datos.vinculos, vacio: 'No hay vínculos.',
        cols: [
          { k: 'a', t: 'Propuso', texto: (v) => v.a.nombre, celda: (v) => h('div', { class: 'quien-c' }, v.a.nombre, h('small', null, v.propuesto_por.nombre)) },
          { k: 'b', t: 'Hacia', texto: (v) => v.b.nombre, celda: (v) => v.b.nombre },
          { k: 'estado', t: 'Estado', texto: (v) => estadoVinculo(v.estado)[1], celda: (v) => { const [c, t] = estadoVinculo(v.estado); return h('span', { class: 'chip ' + c }, t); } },
          { k: 'el', t: 'Desde', texto: (v) => v.el, celda: (v) => fecha(v.el) },
        ],
      });
    } else if (k === 'auditoria') {
      cuerpo = tabla({
        id: 'auditoria', filas: datos.renglones, vacio: 'Todavía no pasó nada.',
        cols: [
          { k: 'el', t: 'Cuándo', texto: (r) => r.el, celda: (r) => fechaHora(r.el) },
          { k: 'quien', t: 'Quién', texto: (r) => r.quien, celda: (r) => h('span', { class: 'quien-c' }, r.quien) },
          { k: 'que', t: 'Qué', texto: (r) => queTexto(r.que), celda: (r) => h('span', { title: r.que }, queTexto(r.que)) },
          { k: 'oficina', t: 'Oficina', texto: (r) => r.oficina || '', celda: (r) => (r.oficina ? h('code', null, r.oficina) : '—') },
          { k: 'a', t: 'Sobre', texto: (r) => r.a || '', celda: (r) => h('span', { class: 'quien-c' }, r.a || '—') },
        ],
      });
    } else {
      cuerpo = tabla({
        id: 'cerradas', filas: datos.oficinas, vacio: 'No hay oficinas cerradas.',
        cols: [
          { k: 'nombre', t: 'Oficina', texto: (o) => `${o.nombre} ${o.id}`, celda: (o) => h('div', { class: 'quien-c' }, o.nombre, h('small', null, `/o/${o.id}/`)) },
          { k: 'tipo', t: 'Tipo', texto: (o) => o.tipo, celda: (o) => (o.tipo === 'personal' ? 'Personal' : 'Compartida') },
          { k: 'tit', t: 'Titulares', texto: (o) => o.titulares.map((t) => t.nombre).join(' '), celda: (o) => o.titulares.map((t) => t.nombre).join(', ') || '—' },
          { k: 'cerro', t: 'Se cerró', texto: (o) => o.cerrada_el, celda: (o) => fechaHora(o.cerrada_el) },
          { k: 'borra', t: 'Se borra el', texto: (o) => o.se_borra_el, celda: (o) => fecha(o.se_borra_el) },
        ],
      });
    }
    return h('main', { id: 'principal', tabindex: '-1', class: 'pagina' }, cabecera, cuerpo);
  }

  // ---------- armado de la pantalla ----------
  function grupo(nombre, ...botones) {
    return h('div', { class: 'grupo' }, h('div', { class: 'botones', role: 'group', 'aria-label': nombre }, botones), h('div', { class: 'nombre-grupo' }, nombre));
  }
  function bc(texto, icono, foco, fn, extra) {
    return h('button', Object.assign({ type: 'button', class: 'bc', 'data-foco': foco, onclick: fn }, extra), ic(icono), texto);
  }

  function pintarCinta() {
    const c = $('#cinta');
    const refrescar = bc('Actualizar', 'i-refrescar', 'cinta-actualizar', () => hacer(async () => {}, 'Actualizado.'));
    if (E.solapa === 'oficinas') {
      const vista = (k, texto, icono) => bc(texto, icono, 'cinta-' + k, () => { E.vista = k; try { localStorage.setItem('cogo.hall.vista', k); } catch (_) { /* nada */ } pintar('cinta-' + k); }, { 'aria-pressed': String(E.vista === k) });
      const buscar = h('input', { type: 'search', placeholder: 'Buscar oficina o persona', 'aria-label': 'Buscar una oficina o una persona', value: E.buscar, oninput: (ev) => { E.buscar = ev.target.value; repintarVista(); } });
      c.replaceChildren(
        grupo('Oficinas', bc('Abrir oficina', 'i-puerta-mas', 'cinta-abrir', abrirOficina, { class: 'bc primario' }), refrescar),
        grupo('Llaves', bc('Dar una llave', 'i-dar-llave', 'cinta-llave', () => darLlave(E.id), { disabled: !E.id })),
        grupo('Ver como', vista('edificio', 'Edificio', 'i-edificio'), vista('hall', 'Hall', 'i-hall')),
        grupo('Encontrar', h('label', { class: 'buscar' }, ic('i-lupa'), buscar)));
    } else if (E.solapa === 'personas') {
      c.replaceChildren(grupo('Personas', bc('Agregar persona', 'i-persona-mas', 'cinta-persona', agregarPersona, { class: 'bc primario' }), refrescar));
    } else {
      c.replaceChildren(grupo('Esta pantalla', refrescar));
    }
  }

  function pintarSolapas() {
    const lista = [{ k: 'oficinas', t: 'Mis oficinas' }, ...(E.yo && E.yo.admin ? SOLAPAS_ADMIN : [])];
    $('#solapas').replaceChildren(...lista.map((s) => h('button', {
      type: 'button', 'data-foco': 'sol-' + s.k, 'aria-current': E.solapa === s.k ? 'page' : null, onclick: () => ir(s.k),
    }, s.t)));
  }

  function pintarQuien() {
    const yo = E.yo;
    const tema = h('button', { type: 'button', class: 'icono-solo', 'aria-label': 'Cambiar entre tema claro y oscuro', title: 'Tema claro u oscuro', onclick: () => {
      try { localStorage.setItem('cogo.theme', temaOscuro() ? 'light' : 'dark'); } catch (_) { /* nada */ }
      aplicarTema();
    } }, ic('i-luna'));
    const salir = yo.raiz ? null : h('a', { class: 'icono-solo', href: '/auth/logout', 'aria-label': 'Salir', title: 'Salir' }, ic('i-salir'));
    $('#quien').replaceChildren(h('span', { class: 'nombre-quien' }, yo.raiz ? 'Llave raíz' : yo.nombre), h('span', { class: 'avatar', 'aria-hidden': 'true' }, inicial(yo.nombre)), tema, ...(salir ? [salir] : []));
  }

  function repintarVista() {
    if (E.solapa !== 'oficinas' || !E.yo) return;
    const lado = $('#detalle');
    const principal = $('#principal');
    if (!principal) return;
    principal.replaceWith(principalOficinas());
    if (lado) lado.setAttribute('aria-label', 'Detalle de la oficina');
  }

  function principalOficinas() {
    return h('main', { id: 'principal', class: 'vista', tabindex: '-1' }, E.vista === 'edificio' ? vistaEdificio() : vistaHall());
  }

  // pintar redibuja todo y, si se pasa un data-foco, devuelve el foco ahí.
  function pintar(foco) {
    const previo = foco || (document.activeElement && document.activeElement.dataset ? document.activeElement.dataset.foco : null);
    pintarSolapas(); pintarQuien(); pintarCinta();
    const cuerpo = $('#cuerpo');
    if (E.solapa === 'oficinas') {
      const lado = h('aside', { class: 'detalle', id: 'detalle', 'aria-label': 'Detalle de la oficina', tabindex: '-1' }, detalle());
      cuerpo.replaceChildren(h('div', { class: 'dos-columnas' }, principalOficinas(), lado));
    } else {
      cuerpo.replaceChildren(pantallaAdmin());
    }
    if (previo) {
      const el = document.querySelector(`[data-foco="${previo.replace(/["\\]/g, '')}"]`);
      if (el) el.focus({ preventScroll: true });
    }
  }

  function mostrarEntrada() {
    $('#solapas').replaceChildren(); $('#quien').replaceChildren(); $('#cinta').replaceChildren();
    $('#cuerpo').replaceChildren(h('div', { class: 'entrada-caja' }, h('h1', null, 'Entrá al edificio'),
      h('p', null, 'Para ver y manejar tus oficinas, entrá con tu cuenta.'), h('a', { class: 'boton', href: '/auth/login' }, 'Entrar')));
  }

  // ---------- carga de datos ----------
  async function cargarYo() { E.yo = await api('GET', 'yo'); E.cargado = Date.now(); }
  async function cargarDetalle() {
    if (!E.id || E.solapa !== 'oficinas') return;
    try {
      const [det, llaves, vinculos] = await Promise.all([api('GET', 'oficinas/' + E.id), api('GET', `oficinas/${E.id}/llaves`), api('GET', `oficinas/${E.id}/vinculos`)]);
      E.det = det; E.llaves = llaves; E.vinculos = vinculos;
    } catch (e) {
      if (e.estado === 404) { E.id = null; E.det = null; E.llaves = null; E.vinculos = null; ponerHash(); } else throw e;
    }
  }
  const RUTAS_ADMIN = { personas: 'personas', todas: 'admin/oficinas', vinculos: 'admin/vinculos', auditoria: 'admin/auditoria', cerradas: 'admin/cerradas' };
  async function cargarAdmin() {
    if (E.solapa === 'oficinas') return;
    E.admin[E.solapa] = await api('GET', RUTAS_ADMIN[E.solapa]);
  }
  function elegirPorDefecto() {
    if (E.id || E.solapa !== 'oficinas' || !E.yo) return;
    const { orden } = pisos();
    if (orden.length) E.id = orden[0].id;
  }
  async function recargar() {
    await cargarYo();
    if (E.solapa === 'oficinas') { elegirPorDefecto(); await cargarDetalle(); } else await cargarAdmin();
    pintar();
  }

  // ---------- navegación por hash ----------
  function ponerHash() {
    const h2 = E.solapa === 'oficinas' ? (E.id ? '#oficinas/' + E.id : '#oficinas') : '#' + E.solapa;
    if (location.hash !== h2) history.replaceState(null, '', h2);
  }
  async function ir(solapa, id) {
    E.solapa = solapa;
    if (solapa === 'oficinas' && id) E.id = id;
    ponerHash();
    try {
      if (solapa === 'oficinas') { elegirPorDefecto(); await cargarDetalle(); } else { await cargarAdmin(); }
    } catch (e) { if (e.estado !== 401) avisar(e.message, 'mal'); }
    pintar('sol-' + solapa);
  }
  function leerHash() {
    const [s, id] = location.hash.replace(/^#/, '').split('/');
    const validas = ['oficinas', ...SOLAPAS_ADMIN.map((x) => x.k)];
    if (validas.includes(s) && (s === 'oficinas' || (E.yo && E.yo.admin))) { E.solapa = s; E.id = s === 'oficinas' && id && /^[a-z0-9][a-z0-9-]{1,39}$/.test(id) ? id : null; }
  }

  async function arrancar() {
    try {
      await cargarYo();
      leerHash();
      if (E.solapa === 'oficinas') { elegirPorDefecto(); await cargarDetalle(); } else await cargarAdmin();
      pintar();
    } catch (e) {
      if (e.estado !== 401) { $('#cuerpo').replaceChildren(h('div', { class: 'entrada-caja' }, h('h1', null, 'No se pudo abrir el hall'), h('p', null, e.message))); }
    }
  }
  window.addEventListener('hashchange', async () => {
    if (!E.yo) return;
    const antes = E.solapa + '/' + E.id;
    leerHash();
    if (E.solapa + '/' + E.id !== antes) await ir(E.solapa, E.id);
  });
  // Al volver a la pestaña después de un rato, se pone al día lo que cambió (una oficina que se apagó, una invitación nueva).
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'visible' && E.yo && Date.now() - E.cargado > 30000 && !$('.modal-back')) recargar().catch(() => {});
  });

  arrancar();
})();
