-- Esquema inicial de Centraliza. Un solo esquema compartido por los módulos (monolito modular);
-- cada tabla pertenece a un único módulo y los demás acceden a ella a través de su servicio.

-- ───────────── MS Usuarios y Roles ─────────────
CREATE TABLE usuarios (
    id                text PRIMARY KEY,
    nombre_usuario    text        NOT NULL,
    correo            text        NOT NULL,
    telefono          text        NOT NULL,
    rol               text        NOT NULL CHECK (rol IN ('administrador', 'usuario')),
    activo            boolean     NOT NULL DEFAULT true,
    correo_verificado boolean     NOT NULL DEFAULT false,
    creado_en         timestamptz NOT NULL DEFAULT now(),
    preferencias      jsonb       NOT NULL,
    hash              text        NOT NULL
);
CREATE UNIQUE INDEX usuarios_correo_uq ON usuarios (lower(correo));
CREATE INDEX usuarios_telefono_idx ON usuarios (telefono);

-- Se guarda el SHA-256 del token, nunca el token: una filtración de la base no permite suplantar sesiones.
CREATE TABLE sesiones (
    token_hash text PRIMARY KEY,
    usuario_id text        NOT NULL REFERENCES usuarios (id) ON DELETE CASCADE,
    expira_en  timestamptz NOT NULL,
    creada_en  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sesiones_usuario_idx ON sesiones (usuario_id);
CREATE INDEX sesiones_expira_idx ON sesiones (expira_en);

CREATE TABLE tokens_contrasena (
    token_hash text PRIMARY KEY,
    usuario_id text        NOT NULL REFERENCES usuarios (id) ON DELETE CASCADE,
    proposito  text        NOT NULL CHECK (proposito IN ('recuperacion', 'confirmacion')),
    expira_en  timestamptz NOT NULL,
    usado      boolean     NOT NULL DEFAULT false
);
CREATE INDEX tokens_contrasena_usuario_idx ON tokens_contrasena (usuario_id);

CREATE TABLE solicitudes_verificacion (
    id              text PRIMARY KEY,
    usuario_id      text        NOT NULL REFERENCES usuarios (id) ON DELETE CASCADE,
    tipo            text        NOT NULL CHECK (tipo IN ('correo', 'telefono')),
    nuevo_valor     text        NOT NULL,
    codigo_hash     text        NOT NULL,
    canal           text        NOT NULL CHECK (canal IN ('sms', 'whatsapp', 'correo')),
    destino         text        NOT NULL,
    expira_en       timestamptz NOT NULL,
    reenviar_desde  timestamptz NOT NULL,
    intentos        int         NOT NULL DEFAULT 0
);
CREATE INDEX solicitudes_usuario_idx ON solicitudes_verificacion (usuario_id);

-- ───────────── MS Notificaciones (solo se persiste en modo simulado) ─────────────
CREATE TABLE mensajes (
    id        text PRIMARY KEY,
    canal     text        NOT NULL CHECK (canal IN ('correo', 'sms', 'whatsapp')),
    destino   text        NOT NULL,
    asunto    text        NOT NULL,
    cuerpo    text        NOT NULL,
    enlace    text,
    codigo    text,
    creado_en timestamptz NOT NULL DEFAULT now(),
    leido     boolean     NOT NULL DEFAULT false
);
CREATE INDEX mensajes_creado_idx ON mensajes (creado_en DESC);

-- ───────────── MS Auditoría ─────────────
CREATE TABLE auditoria (
    id         text PRIMARY KEY,
    tipo       text        NOT NULL,
    accion     text        NOT NULL,
    detalle    text,
    usuario_id text,
    usuario    text        NOT NULL,
    creado_en  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX auditoria_creado_idx ON auditoria (creado_en DESC);
CREATE INDEX auditoria_tipo_idx ON auditoria (tipo, creado_en DESC);

-- ───────────── MS Gestor de Información (ingesta y datos) ─────────────
CREATE TABLE importaciones (
    id        text PRIMARY KEY,
    creada_en timestamptz NOT NULL DEFAULT now(),
    usuario   text        NOT NULL,
    archivos  jsonb       NOT NULL,
    conteos   jsonb       NOT NULL,
    estado    text        NOT NULL CHECK (estado IN ('activa', 'deshecha')),
    originales jsonb      NOT NULL DEFAULT '[]'
);
CREATE INDEX importaciones_creada_idx ON importaciones (creada_en DESC);

CREATE TABLE filas (
    id              text PRIMARY KEY,
    importacion_id  text        NOT NULL REFERENCES importaciones (id),
    archivo         text        NOT NULL,
    numero          int         NOT NULL,
    tipo_planilla   text        NOT NULL CHECK (tipo_planilla IN ('pacientes', 'pagos')),
    doc             text,
    tipo_doc        text,
    fecha_registro  text,
    monto           double precision,
    campos          jsonb       NOT NULL,
    clave_dup       text,
    creada_en       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX filas_importacion_idx ON filas (importacion_id);
CREATE INDEX filas_doc_idx ON filas (doc);
CREATE INDEX filas_clave_dup_idx ON filas (clave_dup);
CREATE INDEX filas_fecha_idx ON filas (fecha_registro);

CREATE TABLE pacientes (
    doc            text PRIMARY KEY,
    tipo_doc       text        NOT NULL,
    campos         jsonb       NOT NULL,
    actualizado_en timestamptz NOT NULL DEFAULT now()
);

-- Catálogo dinámico: columnas extra que aparecieron en las planillas.
CREATE TABLE columnas (
    clave    text PRIMARY KEY,
    etiqueta text NOT NULL,
    tipo     text NOT NULL
);

CREATE TABLE filas_error (
    id             text PRIMARY KEY,
    importacion_id text        NOT NULL REFERENCES importaciones (id),
    fila           jsonb       NOT NULL,
    creada_en      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX filas_error_imp_idx ON filas_error (importacion_id);

CREATE TABLE pendientes (
    id             text PRIMARY KEY,
    importacion_id text        NOT NULL REFERENCES importaciones (id),
    nueva          jsonb       NOT NULL,
    existente_id   text,
    existente      jsonb       NOT NULL,
    creada_en      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX pendientes_imp_idx ON pendientes (importacion_id);

-- Para poder deshacer una importación: filas guardadas que reemplazó y estado previo de los pacientes.
CREATE TABLE importacion_reemplazadas (
    id             bigserial PRIMARY KEY,
    importacion_id text  NOT NULL REFERENCES importaciones (id),
    fila           jsonb NOT NULL
);
CREATE INDEX imp_reemplazadas_idx ON importacion_reemplazadas (importacion_id);

CREATE TABLE importacion_pacientes_previos (
    importacion_id text  NOT NULL REFERENCES importaciones (id),
    doc            text  NOT NULL,
    previo         jsonb,
    PRIMARY KEY (importacion_id, doc)
);

-- ───────────── MS Gestor Documental ─────────────
CREATE TABLE archivos_originales (
    id             text PRIMARY KEY,
    importacion_id text        NOT NULL REFERENCES importaciones (id),
    nombre         text        NOT NULL,
    tipo           text        NOT NULL,
    tamano         bigint      NOT NULL,
    sha256         text        NOT NULL,
    contenido      bytea       NOT NULL,
    subido_en      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX archivos_imp_idx ON archivos_originales (importacion_id);

-- ───────────── Ajustes y versión de datos ─────────────
CREATE TABLE ajustes (
    clave text PRIMARY KEY,
    valor jsonb NOT NULL
);

-- Contador que sube con cada cambio de datos: permite invalidar cachés de consultas entre instancias.
CREATE TABLE datos_version (
    id      int    PRIMARY KEY CHECK (id = 1),
    version bigint NOT NULL DEFAULT 0
);
INSERT INTO datos_version (id, version) VALUES (1, 0);

-- ───────────── MS Plantillas de Reporte ─────────────
CREATE TABLE plantillas (
    id             text PRIMARY KEY,
    nombre         text        NOT NULL,
    nombre_norm    text        NOT NULL,
    descripcion    text        NOT NULL DEFAULT '',
    archivos       jsonb       NOT NULL,
    filtros        jsonb       NOT NULL,
    campo_fecha    text        NOT NULL,
    unidad         text        NOT NULL CHECK (unidad IN ('filas', 'citas')),
    uso_veces      int         NOT NULL DEFAULT 0,
    ultimo_uso     timestamptz,
    creada_en      timestamptz NOT NULL DEFAULT now(),
    actualizada_en timestamptz NOT NULL DEFAULT now(),
    eliminada_en   timestamptz
);
-- El nombre debe ser único solo entre las plantillas vigentes (las eliminadas son recuperables).
CREATE UNIQUE INDEX plantillas_nombre_vigente_uq ON plantillas (nombre_norm) WHERE eliminada_en IS NULL;

-- ───────────── MS Reportes ─────────────
-- Archivos generados, disponibles para descarga por tiempo limitado.
CREATE TABLE reportes_generados (
    id         text PRIMARY KEY,
    usuario_id text        NOT NULL,
    nombre     text        NOT NULL,
    formato    text        NOT NULL,
    contenido  bytea       NOT NULL,
    creado_en  timestamptz NOT NULL DEFAULT now(),
    expira_en  timestamptz NOT NULL
);
CREATE INDEX reportes_expira_idx ON reportes_generados (expira_en);
