const { findStarModules, executeStarFile, deleteFile } = require('./helper');
const express = require('express');
const fs = require('fs');
const path = require('path');
const bodyParser = require('body-parser');
const { fail } = require('assert');

const port = 3000;

const app = express();

app.use(express.static(path.join(__dirname, './public')));

// Middleware to parse JSON bodies
app.use(bodyParser.json());


let starModules = findStarModules('star_modules');
let failedStarModules = [];

const outputLocation = 'G:/projects/Hardware/MatrixDisplay/ByteBoardAPI/output/res.webp';

let currentIndex = 0;

app.get('/api/apps/execute', async (req, res) => {

    try {
        await executeNextStarFile();
    
        res.setHeader('Content-Type', 'image/webp');
        const stream = fs.createReadStream(outputLocation);
        await stream.pipe(res);
    
        stream.on('end', () => {
            deleteFile(outputLocation);
        });

        stream.on('error', (err) => {
            res.status(500).send('Error executing starlark file.');
        })
    }
    catch (err) {
        console.error('error in get image', err);
        res.status(500).send('Error executing starlark file.');
    }

});

app.get('/api/apps', async (req, res) => {

    try {  
        res.setHeader('Content-Type', 'application/json');
        res.json(starModules);
    }
    catch (err) {
        console.error('error returning app list', err);
    }
});

app.get('/api/apps/failed', async (req, res) => {
    try {  
        res.setHeader('Content-Type', 'application/json');
        res.json(failedStarModules);
    }
    catch (err) {
        console.error('error returning app list', err);
    }
});

app.get('/api/apps/:name/schema', async (req, res) => {

    const name = req.params.name;

    try {  
        res.setHeader('Content-Type', 'application/json');
        res.json({"foo": "bar"});
    }
    catch (err) {
        console.error('error fetching app schema', name, err);
    }
});

app.post('/api/apps/:name/config', async (req, res) => {
    
    const name = req.params.name;
    const postData = req.body;

    try {  
        res.status(200).end();
    }
    catch (err) {
        console.error('error setting config', err);
    }
});

app.get('/api/rescan', (req, res) => {
    starModules = findStarModules('star_modules');
    failedStarModules = [];
    currentIndex = 0;
    console.log(`star_modules rescan completed.`);
    console.log(`failedStarModules reset`);
    return res.status(200).end();
});

app.listen(port, () => {
    console.log(`App listening at http://localhost:${port}`);
});

async function executeNextStarFile() {
    if (starModules.length === 0) {
        console.error('no star modules available to run');
        return res.status(204).end();
    }

    let successful = false;
    let startPoint = currentIndex;

    while (!successful) {
        const currentStarModule = starModules[currentIndex];

        try {
            await executeStarFile(currentStarModule, outputLocation);
        
            successful = true;
        }
        catch (err) {
            console.warn(currentStarModule, err);
            starModules.splice(currentIndex, 1);

            failedStarModules.push({module: currentStarModule, error: err.message});
            // If currentIndex is now out of range, reset it to 0
            if (currentIndex >= starModules.length) {
                currentIndex = 0;
            }
        }
    
        currentIndex = (currentIndex + 1) % starModules.length;

        if (currentIndex == startPoint)
            break;
    }

    return successful;
}